package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/aethuel/fluxergo/internal/quirks"
)

func main() {
	root := flag.String("root", "..", "Projektordner")
	flag.Parse()
	log.SetFlags(0)
	for _, t := range []struct{ spec, pkg string }{{"openapi.json", "rest"}, {"admin.json", "admin"}} {
		data, err := os.ReadFile(filepath.Join(*root, "api", t.spec))
		if os.IsNotExist(err) {
			log.Printf("api/%s is missing, %s stays as it is", t.spec, t.pkg)
			continue
		}
		if err != nil {
			log.Fatal(err)
		}
		var s Spec
		if err := json.Unmarshal(data, &s); err != nil {
			log.Fatal(err)
		}
		g := newGen(t.pkg, &s)
		for name, src := range g.run() {
			out, err := format.Source(src)
			if err != nil {
				_ = os.WriteFile(filepath.Join(os.TempDir(), name), src, 0o600)
				log.Fatalf("%s: %v", name, err)
			}
			if err := os.WriteFile(filepath.Join(*root, t.pkg, name), out, 0o644); err != nil {
				log.Fatal(err)
			}
		}
		log.Printf("%s: %d operations, %d types, %d without a fixed shape", t.pkg, len(g.ops), len(g.decls), g.raws)
	}
}

// --- Spec ---

type Spec struct {
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]*Schema `json:"schemas"`
	} `json:"components"`
}

type Op struct {
	ID          string                `json:"operationId"`
	Summary     string                `json:"summary"`
	Deprecated  bool                  `json:"deprecated"`
	Security    []map[string][]string `json:"security"`
	Parameters  []Param               `json:"parameters"`
	RequestBody *struct {
		Required bool               `json:"required"`
		Content  map[string]Content `json:"content"`
	} `json:"requestBody"`
	Responses map[string]struct {
		Content map[string]Content `json:"content"`
	} `json:"responses"`

	method, path string
}

type Param struct {
	Name     string  `json:"name"`
	In       string  `json:"in"`
	Required bool    `json:"required"`
	Schema   *Schema `json:"schema"`
}

type Content struct {
	Schema *Schema `json:"schema"`
}

type Schema struct {
	Ref         string             `json:"$ref,omitempty"`
	Type        any                `json:"type,omitempty"`
	Format      string             `json:"format,omitempty"`
	Description string             `json:"description,omitempty"`
	Properties  map[string]*Schema `json:"properties,omitempty"`
	Required    []string           `json:"required,omitempty"`
	Items       *Schema            `json:"items,omitempty"`
	AnyOf       []*Schema          `json:"anyOf,omitempty"`
	OneOf       []*Schema          `json:"oneOf,omitempty"`
	Additional  any                `json:"additionalProperties,omitempty"`
	Enum        []any              `json:"enum,omitempty"`
	Const       any                `json:"const,omitempty"`
	EnumNames   []string           `json:"x-enumNames,omitempty"`
	Flags       []Flag             `json:"x-bitflagValues,omitempty"`
}

type Flag struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (s *Schema) additional() *Schema {
	if m, ok := s.Additional.(map[string]any); ok {
		data, _ := json.Marshal(m)
		out := &Schema{}
		_ = json.Unmarshal(data, out)
		return out
	}
	return nil
}

// --- Generator ---

type kind int

const (
	kRaw kind = iota
	kString
	kInt
	kFloat
	kBool
	kTime
	kSlice
	kMap
	kStruct
	kOther // custom types whose zero value means "missing", e.g. Permissions
)

type goType struct {
	name string
	kind kind
	enum bool
}

type gen struct {
	pkg   string
	sup   string // prefix for the helper types from rest
	spec  *Spec
	input map[string]bool // schemas used in requests
	names map[string]string
	decls map[string]string // type name → source
	shape map[string]string // shape of an anonymous type → name
	refs  map[string]goType
	ops   []*Op
	raws  int
}

func newGen(pkg string, s *Spec) *gen {
	g := &gen{pkg: pkg, spec: s, input: map[string]bool{}, names: map[string]string{}, decls: map[string]string{}, shape: map[string]string{}, refs: map[string]goType{}}
	if pkg != "rest" {
		g.sup = "rest."
	}
	return g
}

// Names taken by the handwritten part.
var reserved = []string{"Client", "Error", "FieldError", "File", "Auth", "Bot", "User", "Bearer", "Admin", "Operation", "Request", "Path", "Raw",
	"Snowflake", "Int64", "Permissions", "Scalar", "Nullable", "Set", "Null", "Endpoints", "New", "WithReason", "Anonymous", "Options", "Ops", "Event", "Events",
	"RateLimitData", "RateLimitError", "APIRequest", "Proxy"}

func (g *gen) run() map[string][]byte {
	for path, methods := range g.spec.Paths {
		for method, raw := range methods {
			var op Op
			if err := json.Unmarshal(raw, &op); err != nil || op.ID == "" || quirks.Inbound[op.ID] {
				continue
			}
			op.method, op.path = strings.ToUpper(method), path
			g.ops = append(g.ops, &op)
		}
	}
	slices.SortFunc(g.ops, func(a, b *Op) int { return strings.Compare(a.ID, b.ID) })

	// Schema names: the suffix "Schema" is dropped if the name stays free.
	taken := map[string]bool{}
	for _, r := range reserved {
		taken[r] = true
	}
	for _, n := range slices.Sorted(maps.Keys(g.spec.Components.Schemas)) {
		if !strings.HasSuffix(n, "Schema") {
			name := camel(n)
			if taken[name] {
				name += "Object"
			}
			g.names[n], taken[name] = name, true
		}
	}
	for _, n := range slices.Sorted(maps.Keys(g.spec.Components.Schemas)) {
		if short := camel(strings.TrimSuffix(n, "Schema")); strings.HasSuffix(n, "Schema") {
			if taken[short] {
				short = camel(n)
			}
			g.names[n], taken[short] = short, true
		}
	}
	for _, op := range g.ops {
		if op.RequestBody != nil {
			for _, c := range op.RequestBody.Content {
				g.markInput(c.Schema)
			}
		}
	}

	files := map[string][]byte{"zz_operations.go": g.operations()}
	files["zz_types.go"] = g.types()
	files["zz_operations_test.go"] = g.testTable()
	if g.sup == "" {
		files["zz_codes.go"] = g.codes()
		files["../zz_enums.go"] = enums(string(files["zz_types.go"]))
	}
	return files
}

const generated = "// Code generated by internal/gen. DO NOT EDIT.\n\n"

// Error codes as plain strings, so that they can be compared with Error.Code.
func (g *gen) codes() []byte {
	var b bytes.Buffer
	b.WriteString(generated + "package rest\n\n// Error codes, see Error.Code and IsCode.\nconst (\n")
	if s := g.spec.Components.Schemas["APIErrorCode"]; s != nil {
		for _, v := range s.Enum {
			fmt.Fprintf(&b, "\tCode%s = %q\n", camel(fmt.Sprint(v)), v)
		}
	}
	b.WriteString(")\n")
	return b.Bytes()
}

// What bots compare with, named and written as in discord.js: fluxer.ChannelType.GuildText.
var enumNames = []struct{ name, from, doc string }{
	{"ChannelType", "ChannelType", "the kinds of channels, see Channel.Type"},
	{"MessageType", "MessageType", "the kinds of messages, see Message.Type"},
	{"MessageFlags", "MessageFlags", "the bits of Message.Flags"},
	{"PermissionFlagsBits", "Permissions", "the permissions, combine them with |"},
	{"AuditLogEvent", "AuditLogActionType", "what an audit log entry can be about"},
	{"GuildVerificationLevel", "GuildVerificationLevel", "how much a user has to prove before writing"},
	{"GuildExplicitContentFilter", "GuildExplicitContentFilter", "whose pictures are checked"},
	{"GuildDefaultMessageNotifications", "DefaultMessageNotifications", "what members are notified about"},
	{"GuildMFALevel", "GuildMFALevel", "whether moderators need a second factor"},
	{"GuildNSFWLevel", "NSFWLevel", "whether a guild is for adults"},
	{"GuildSystemChannelFlags", "SystemChannelFlags", "what does not appear in the system channel"},
	{"OverwriteType", "ChannelOverwriteType", "whom a permission overwrite is for"},
	{"WebhookType", "WebhookType", "the kinds of webhooks"},
	{"MessageReferenceType", "MessageReferenceType", "whether a message answers another one or forwards it"},
	{"StageInstancePrivacyLevel", "StageInstancePrivacyLevel", "who can see a stage"},
	{"AttachmentFlags", "MessageAttachmentFlags", "the bits of Attachment.Flags"},
	{"UserFlags", "PublicUserFlags", "the bits of User.Flags"},
	{"RelationshipType", "RelationshipTypes", "what somebody is to a user account"},
}

// What the API document leaves out, see rest/extra.go.
var enumExtras = map[string][]string{
	"Permissions":     {"ManageThreads", "CreatePublicThreads", "CreatePrivateThreads", "SendMessagesInThreads"},
	"MessageFlags":    {"FailedToMentionSomeRolesInThread"},
	"PublicUserFlags": {"ProfileHidden"},
}

var enumRenames = map[string]string{"VoiceMessage": "IsVoiceMessage", "UseVad": "UseVAD"}

var constant = regexp.MustCompile(`(?m)^\t(\w+)\s+\w+\s+= `)

func enums(types string) []byte {
	var b bytes.Buffer
	b.WriteString(generated + "package fluxer\n\nimport \"github.com/aethuel/fluxergo/rest\"\n")
	for _, e := range enumNames {
		_, block, ok := strings.Cut(types, "// Values of "+e.from+".\n")
		if !ok {
			log.Fatalf("no values of %s", e.from)
		}
		block, _, _ = strings.Cut(block, "\n)")
		var names, consts []string
		for _, m := range constant.FindAllStringSubmatch(block, -1) {
			short := m[1]
			for _, prefix := range []string{e.from, strings.TrimSuffix(e.from, "s")} {
				short = strings.TrimPrefix(short, prefix)
			}
			names, consts = append(names, cmpOr(enumRenames[short], short)), append(consts, m[1])
		}
		for _, n := range enumExtras[e.from] {
			names, consts = append(names, n), append(consts, strings.TrimSuffix(e.from, "s")+n)
		}
		fmt.Fprintf(&b, "\n// %[1]s are %[2]s.\nvar %[1]s = struct {\n\t%[3]s rest.%[4]s\n}{\n", e.name, e.doc, strings.Join(names, ",\n\t"), e.from)
		for i, n := range names {
			fmt.Fprintf(&b, "\t%s: rest.%s,\n", n, consts[i])
		}
		b.WriteString("}\n")
	}
	return b.Bytes()
}

func (g *gen) markInput(s *Schema) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		n := refName(s.Ref)
		if !g.input[n] {
			g.input[n] = true
			g.markInput(g.spec.Components.Schemas[n])
		}
		return
	}
	for _, p := range s.Properties {
		g.markInput(p)
	}
	for _, v := range slices.Concat(s.AnyOf, s.OneOf) {
		g.markInput(v)
	}
	g.markInput(s.Items)
	g.markInput(s.additional())
}

func refName(ref string) string { return ref[strings.LastIndexByte(ref, '/')+1:] }

// --- Types ---

// Separates null from the other variants.
func (g *gen) split(s *Schema) (*Schema, bool) {
	if s == nil {
		return &Schema{}, false
	}
	if list, ok := s.Type.([]any); ok {
		out, null, rest := *s, false, []any{}
		for _, t := range list {
			if t == "null" {
				null = true
			} else {
				rest = append(rest, t)
			}
		}
		if len(rest) == 1 {
			out.Type = rest[0]
		} else {
			out.Type = nil
			for _, t := range rest {
				out.AnyOf = append(out.AnyOf, &Schema{Type: t})
			}
		}
		return &out, null
	}
	if union := slices.Concat(s.AnyOf, s.OneOf); len(union) > 0 {
		null := false
		var rest []*Schema
		for _, u := range union {
			if u.Type == "null" {
				null = true
				continue
			}
			base, n := g.split(u)
			null = null || n
			rest = append(rest, base)
		}
		if len(rest) == 1 {
			out := *rest[0]
			if out.Description == "" {
				out.Description = s.Description
			}
			return &out, null
		}
		out := *s
		out.AnyOf, out.OneOf = rest, nil
		return &out, null
	}
	if s.Ref != "" {
		if t := g.spec.Components.Schemas[refName(s.Ref)]; t != nil {
			if _, null := g.split(t); null {
				return s, true
			}
		}
	}
	return s, false
}

// Fields that don't fit into int on 32-bit systems.
var wide = regexp.MustCompile(`(Size|Bytes|Timestamp|MS|Ms|At|Usage|Before|After)$`)

// hint names anonymous types, in means: part of a request.
func (g *gen) typeOf(s *Schema, hint string, in bool) goType {
	s, _ = g.split(s)
	if s.Ref != "" {
		return g.named(refName(s.Ref))
	}
	if len(s.AnyOf) > 0 {
		m, ok := g.merge(s.AnyOf)
		if !ok {
			g.raws++
			return goType{g.sup + "Raw", kRaw, false}
		}
		m.Format = cmpOr(m.Format, s.Format)
		m.Description = cmpOr(s.Description, m.Description)
		return g.typeOf(m, hint, in)
	}
	switch {
	case s.Format == "snowflake":
		return goType{g.sup + "Snowflake", kString, false}
	case s.Format == "int64" && s.Type != "integer":
		if len(s.Flags) > 0 {
			return g.enum(s, hint)
		}
		return goType{g.sup + "Int64", kInt, false}
	case s.Type == "scalar":
		return goType{g.sup + "Scalar", kString, false}
	}
	if s.Type == nil {
		switch {
		case len(s.Properties) > 0:
			s.Type = "object"
		case s.Const != nil || len(s.Enum) > 0:
			s.Type = jsonType(slices.Concat([]any{}, s.Enum, one(s.Const))[0])
		}
	}
	switch s.Type {
	case "string":
		if len(s.Enum) > 1 {
			return g.enum(s, hint)
		}
		if s.Format == "date-time" {
			return goType{"time.Time", kTime, false}
		}
		return goType{"string", kString, false}
	case "integer":
		if len(s.Enum) > 1 && len(s.EnumNames) == len(s.Enum) || len(s.Flags) > 0 {
			return g.enum(s, hint)
		}
		if !wide.MatchString(hint) {
			return goType{"int", kInt, false}
		}
		return goType{"int64", kInt, false}
	case "number":
		if len(s.Enum) > 1 && len(s.EnumNames) == len(s.Enum) {
			cp := *s
			cp.Type = "integer"
			return g.enum(&cp, hint)
		}
		if s.Const != nil || len(s.Enum) > 0 {
			return goType{"int", kInt, false}
		}
		return goType{"float64", kFloat, false}
	case "boolean":
		return goType{"bool", kBool, false}
	case "array":
		e := g.typeOf(s.Items, singular(hint), in)
		if _, null := g.split(s.Items); null && e.kind != kSlice && e.kind != kRaw {
			e.name = "*" + e.name
		}
		if strings.HasSuffix(hint, "Roles") && e.name == "string" {
			e.name = g.sup + "Snowflake" // the spec states no format here
		}
		return goType{"[]" + e.name, kSlice, false}
	case "object":
		if len(s.Properties) > 0 {
			return g.anonymous(s, hint, in)
		}
		if v := s.additional(); v != nil && (v.Type != nil || v.Ref != "" || len(v.AnyOf) > 0) {
			e := g.typeOf(v, singular(hint), in)
			if _, null := g.split(v); null && e.kind != kSlice && e.kind != kRaw {
				e.name = "*" + e.name
			}
			return goType{"map[string]" + e.name, kMap, false}
		}
	}
	g.raws++
	return goType{g.sup + "Raw", kRaw, false}
}

func one(v any) []any {
	if v == nil {
		return nil
	}
	return []any{v}
}

func jsonType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return "boolean"
	}
	return "integer"
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// A union becomes one type: objects with all fields, enums with all values.
func (g *gen) merge(list []*Schema) (*Schema, bool) {
	var flat []*Schema
	seen := map[string]bool{}
	var add func(s *Schema)
	add = func(s *Schema) {
		s, _ = g.split(s)
		for s.Ref != "" {
			t := g.spec.Components.Schemas[refName(s.Ref)]
			t, _ = g.split(t)
			s = t
		}
		if len(s.AnyOf) > 0 {
			for _, u := range s.AnyOf {
				add(u)
			}
			return
		}
		cp := *s
		cp.Description = ""
		key, _ := json.Marshal(cp)
		if !seen[string(key)] {
			seen[string(key)] = true
			flat = append(flat, s)
		}
	}
	for _, s := range list {
		add(s)
	}
	if len(flat) == 1 {
		cp := *flat[0]
		return &cp, true
	}
	typ := ""
	for _, s := range flat {
		t, _ := s.Type.(string)
		if t == "" && (s.Const != nil || len(s.Enum) > 0) {
			t = jsonType(slices.Concat(one(s.Const), s.Enum)[0])
		}
		if t == "number" {
			t = "integer"
			if s.Const == nil && len(s.Enum) == 0 {
				t = "number"
			}
		}
		switch {
		case typ == "" || typ == t:
			typ = t
		case isScalar(typ) && isScalar(t):
			typ = "scalar"
		default:
			return nil, false
		}
	}
	out := &Schema{Type: typ}
	switch typ {
	case "scalar", "boolean", "number":
		return out, true
	case "string", "integer":
		for _, s := range flat {
			out.Format = s.Format
			vals := slices.Concat(one(s.Const), s.Enum)
			if len(vals) == 0 {
				out.Enum, out.EnumNames = nil, nil
				return out, true
			}
			for i, v := range vals {
				if slices.Contains(out.Enum, v) {
					continue
				}
				out.Enum = append(out.Enum, v)
				if len(s.EnumNames) == len(vals) {
					out.EnumNames = append(out.EnumNames, s.EnumNames[i])
				}
			}
		}
		if len(out.EnumNames) != len(out.Enum) {
			out.EnumNames = nil
		}
		return out, true
	case "array":
		var items []*Schema
		for _, s := range flat {
			items = append(items, s.Items)
		}
		out.Items = &Schema{AnyOf: items}
		return out, true
	case "object":
		props := map[string][]*Schema{}
		for _, s := range flat {
			if len(s.Properties) == 0 && s.additional() != nil {
				return nil, false
			}
			for n, p := range s.Properties {
				props[n] = append(props[n], p)
			}
		}
		out.Properties = map[string]*Schema{}
		for n, ps := range props {
			if len(ps) == 1 {
				out.Properties[n] = ps[0]
			} else {
				out.Properties[n] = &Schema{AnyOf: ps, Description: ps[0].Description}
			}
			required := len(ps) == len(flat)
			for _, s := range flat {
				required = required && slices.Contains(s.Required, n)
			}
			if required {
				out.Required = append(out.Required, n)
			}
		}
		slices.Sort(out.Required)
		return out, true
	}
	return nil, false
}

func isScalar(t string) bool {
	return t == "string" || t == "integer" || t == "number" || t == "scalar"
}

func (g *gen) named(n string) goType {
	if t, ok := g.refs[n]; ok {
		return t
	}
	s := g.spec.Components.Schemas[n]
	if s == nil {
		log.Fatalf("missing schema %s", n)
	}
	name := g.names[n]
	base, _ := g.split(s)
	switch n { // the admin spec states no format for these
	case "SnowflakeType", "SnowflakeStringType":
		return goType{g.sup + "Snowflake", kString, false}
	case "Int64Type", "UnsignedInt64Type":
		return goType{g.sup + "Int64", kInt, false}
	}
	if n == "Permissions" {
		g.refs[n] = goType{g.sup + "Permissions", kInt, false}
		if g.sup == "" {
			var names strings.Builder
			for _, f := range base.Flags {
				fmt.Fprintf(&names, "\t{%s, %q},\n", f.Value, f.Name)
			}
			g.decls["Permissions"] = g.constants(base, "Permissions", "Permission", "Permissions") +
				"\nvar permissionNames = []permissionName{\n" + names.String() + "}\n"
		}
		return g.refs[n]
	}
	if len(base.AnyOf) > 0 {
		if m, ok := g.merge(base.AnyOf); ok {
			m.Format, m.Description = cmpOr(base.Format, m.Format), cmpOr(base.Description, m.Description)
			base = m
		}
	}
	if base.Type == "object" && len(base.Properties) > 0 {
		t := goType{name, kStruct, false}
		g.refs[n] = t // before the fields: schemas can refer to themselves
		g.decls[name] = ""
		g.structure(name, base, g.input[n])
		return t
	}
	t := g.typeOf(base, name, g.input[n])
	g.refs[n] = t
	return t
}

func (g *gen) anonymous(s *Schema, hint string, in bool) goType {
	key := shapeKey(s, in)
	if n, ok := g.shape[key]; ok {
		return goType{n, kStruct, false}
	}
	name := g.free(hint)
	g.shape[key] = name
	g.decls[name] = ""
	g.structure(name, s, in)
	return goType{name, kStruct, false}
}

func shapeKey(s *Schema, in bool) string {
	cp := *s
	cp.Description = ""
	data, _ := json.Marshal(cp)
	return fmt.Sprint(in) + regexp.MustCompile(`"description":"(\\.|[^"\\])*",?`).ReplaceAllString(string(data), "")
}

func (g *gen) free(hint string) string {
	used := func(n string) bool {
		if _, ok := g.decls[n]; ok || slices.Contains(reserved, n) {
			return true
		}
		for _, v := range g.names {
			if v == n {
				return true
			}
		}
		return false
	}
	name := hint
	for i := 2; used(name); i++ {
		name = hint + strconv.Itoa(i)
	}
	return name
}

// enumKey tells enums apart. Numbers alone are not enough: 0 and 1 mean something else everywhere.
func enumKey(s *Schema) string {
	like := &Schema{Type: s.Type, Enum: s.Enum, Flags: s.Flags}
	if s.Type != "string" {
		like.EnumNames = s.EnumNames
	}
	return "enum" + shapeKey(like, false)
}

func (g *gen) enum(s *Schema, hint string) goType {
	k, base := kString, "string"
	if s.Type != "string" || len(s.Flags) > 0 {
		k, base = kInt, "int64"
	}
	t := goType{"", k, true}
	key := enumKey(s)
	own := slices.Contains(slices.Collect(maps.Values(g.names)), hint) // named schema: a type of its own
	if n, ok := g.shape[key]; ok && !own {
		t.name = n
		return t
	}
	// Named schemas keep their name even if it seems taken.
	name := hint
	if _, exists := g.decls[name]; exists || !slices.Contains(slices.Collect(maps.Values(g.names)), name) {
		name = g.free(hint)
	}
	g.shape[key] = name
	prefix := name
	if len(s.Flags) > 0 {
		prefix = strings.TrimSuffix(name, "s")
	}
	g.decls[name] = fmt.Sprintf("type %s %s\n\n%s", name, base, g.constants(s, name, prefix, name))
	t.name = name
	return t
}

func (g *gen) constants(s *Schema, typ, prefix, title string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// Values of %s.\nconst (\n", title)
	seen := map[string]bool{}
	add := func(name, value string) {
		name = prefix + camel(name)
		if seen[name] {
			return
		}
		seen[name] = true
		fmt.Fprintf(&b, "\t%s %s = %s\n", name, typ, value)
	}
	for _, f := range s.Flags {
		add(f.Name, f.Value)
	}
	for i, v := range s.Enum {
		switch v := v.(type) {
		case string:
			name := v
			if v == "" {
				name = "none"
			}
			add(name, strconv.Quote(v))
		case float64:
			name := "Value" + strings.ReplaceAll(fmt.Sprint(int64(v)), "-", "Minus")
			if len(s.EnumNames) == len(s.Enum) {
				name = s.EnumNames[i]
			}
			add(name, fmt.Sprint(int64(v)))
		}
	}
	b.WriteString(")\n")
	return b.String()
}

// Fields whose type the spec gives as a plain number.
var overrides = map[string]string{
	"ChannelCreateRequest.type":     "ChannelType",
	"ChannelUpdateRequestBody.type": "ChannelType",
	"StartThreadRequestBody.type":   "ChannelType",
}

func (g *gen) structure(name string, s *Schema, in bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "type %s struct {\n", name)
	used := map[string]bool{}
	for _, p := range sortedProps(s) {
		prop := s.Properties[p]
		field := camel(p)
		if used[field] {
			field += "Alt"
		}
		used[field] = true
		_, null := g.split(prop)
		t := g.typeOf(prop, name+field, in)
		if t.name == g.sup+"Int64" && (p == "permissions" || p == "allow" || p == "deny") {
			t.name = g.sup + "Permissions"
		}
		if o, ok := overrides[name+"."+p]; ok {
			t = g.named(o)
		}
		optional := !slices.Contains(s.Required, p)
		typ, tag := g.fieldType(t, optional, null, in)
		if !in && !null && strings.HasSuffix(p, "flags") {
			typ = t.name // "missing" means the same as 0 here: nothing set
		}
		fmt.Fprintf(&b, "\t%s %s `json:\"%s%s\"`\n", field, typ, p, tag)
	}
	if len(s.Properties) > 0 && (quirks.Open[name] || s.Additional != nil && s.Additional != false) {
		fmt.Fprintf(&b, "\t// Extra holds all fields the spec does not list individually.\n\tExtra map[string]%sRaw `json:\",embed\"`\n", g.sup)
	}
	b.WriteString("}\n")
	g.decls[name] = b.String()
}

// Decides how "missing" and "null" look (see wiki/REST-API.md).
func (g *gen) fieldType(t goType, optional, null, in bool) (typ, tag string) {
	if t.kind == kRaw {
		return t.name, ",omitzero"
	}
	if in {
		switch {
		case null && optional:
			return g.sup + "Nullable[" + t.name + "]", ",omitzero"
		case null:
			return g.sup + "Nullable[" + t.name + "]", ""
		case !optional:
			return t.name, ""
		case t.kind == kSlice || t.kind == kMap:
			return t.name, ",omitzero"
		}
		return "*" + t.name, ",omitzero"
	}
	switch t.kind {
	case kString, kSlice, kMap:
	case kStruct, kTime:
		if optional || null {
			return "*" + t.name, ",omitzero"
		}
	case kBool: // omitted means "no"
		if null {
			return "*" + t.name, ",omitzero"
		}
	default: // otherwise a missing number would look like a real 0
		if null || optional {
			return "*" + t.name, ",omitzero"
		}
	}
	if optional || null {
		tag = ",omitzero"
	}
	return t.name, tag
}

func sortedProps(s *Schema) []string {
	names := slices.Sorted(maps.Keys(s.Properties))
	slices.SortStableFunc(names, func(a, b string) int { return rank(a) - rank(b) })
	return names
}

func rank(n string) int {
	if n == "id" {
		return 0
	}
	return 1
}

func (g *gen) types() []byte {
	var b bytes.Buffer
	body := strings.Builder{}
	for _, n := range slices.Sorted(maps.Keys(g.decls)) {
		body.WriteString(g.decls[n])
		body.WriteString("\n")
	}
	g.header(&b, body.String())
	b.WriteString(body.String())
	return b.Bytes()
}

func (g *gen) header(b *bytes.Buffer, body string) {
	fmt.Fprintf(b, "// Code generated by internal/gen. DO NOT EDIT.\n\npackage %s\n\nimport (\n", g.pkg)
	for _, i := range []struct{ use, path string }{{"context.", "context"}, {"io.", "io"}, {"strconv.", "strconv"}, {"time.", "time"}, {"rest.", "github.com/aethuel/fluxergo/rest"}} {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(i.use)).MatchString(body) {
			fmt.Fprintf(b, "\t%q\n", i.path)
		}
	}
	b.WriteString(")\n\n")
}

// --- Operations ---

type call struct {
	op                *Op
	name              string
	args              []string // signature after ctx
	testArgs          []string
	path              string
	major, majorName  string
	ids               uint8
	hasQuery, hasFile bool
	body, result      string
	form, empty, raw  bool
	resultKind        kind
}

func (g *gen) operations() []byte {
	var body strings.Builder
	for _, op := range g.ops {
		c := g.call(op)
		g.write(&body, c)
	}
	var b bytes.Buffer
	g.header(&b, body.String())
	if g.sup == "" {
		g.table(&b)
	}
	b.WriteString(body.String())
	return b.Bytes()
}

// All operations in one place, for calls with types of one's own and to find the one that belongs to an address.
func (g *gen) table(b *bytes.Buffer) {
	names := make([]string, len(g.ops))
	for i, op := range g.ops {
		names[i] = camel(op.ID)
	}
	fmt.Fprintf(b, "// Ops are all operations of the API, see Request.Op.\nvar Ops = struct {\n\t%s *Operation\n}{\n", strings.Join(names, ",\n\t"))
	for _, n := range names {
		fmt.Fprintf(b, "\t%[1]s: &op%[1]s,\n", n)
	}
	b.WriteString("}\n\nvar allOps = []*Operation{\n")
	for _, n := range names {
		fmt.Fprintf(b, "\t&op%s,\n", n)
	}
	b.WriteString("}\n\n")
}

var placeholder = regexp.MustCompile(`\{([^}]+)\}`)

func (g *gen) call(op *Op) *call {
	c := &call{op: op, name: camel(op.ID)}
	params := map[string]Param{}
	var query []Param
	for _, p := range op.Parameters {
		switch p.In {
		case "path":
			params[p.Name] = p
		case "query":
			query = append(query, p)
		}
	}
	var path strings.Builder
	path.WriteString("\tvar p " + g.sup + "Path\n")
	rest := op.path
	for n, m := range placeholder.FindAllStringSubmatch(op.path, -1) {
		i := strings.Index(rest, m[0])
		fmt.Fprintf(&path, "\tp.Lit(%q)\n", rest[:i])
		rest = rest[i+len(m[0]):]
		t := goType{"string", kString, false}
		if p, ok := params[m[1]]; ok {
			t = g.typeOf(p.Schema, c.name+camel(m[1]), true)
		}
		arg := lower(camel(m[1]))
		c.args = append(c.args, arg+" "+t.name)
		expr := arg
		switch {
		case t.kind == kInt:
			expr = "strconv.FormatInt(int64(" + arg + "), 10)"
			c.testArgs = append(c.testArgs, "7")
		case t.name != "string":
			expr = "string(" + arg + ")"
			c.testArgs = append(c.testArgs, `"7"`)
		default:
			c.testArgs = append(c.testArgs, `"7"`)
		}
		if strings.HasSuffix(t.name, "Snowflake") {
			c.ids |= 1 << n
		}
		fmt.Fprintf(&path, "\tp.Arg(%s)\n", expr)
		if c.major == "" && majors[m[1]] {
			c.major, c.majorName = expr, m[1]
		}
	}
	if rest != "" {
		fmt.Fprintf(&path, "\tp.Lit(%q)\n", rest)
	}

	if op.RequestBody != nil {
		content, ok := op.RequestBody.Content["application/json"]
		_, multi := op.RequestBody.Content["multipart/form-data"]
		if !ok {
			content, c.form = op.RequestBody.Content["multipart/form-data"], true
		}
		if base := g.deref(content.Schema); base.Type == "object" && len(base.Properties) == 0 && base.additional() == nil {
			c.empty = true // {} is required but contributes nothing
		} else {
			t := g.typeOf(content.Schema, c.name+"Body", true)
			c.body = t.name
			if t.kind == kStruct {
				c.body = "*" + t.name
			}
			c.args = append(c.args, "body "+c.body)
			c.testArgs = append(c.testArgs, "fill["+c.body+"](t)")
		}
		if ok && multi {
			c.hasFile = true
		}
	}
	if len(query) > 0 {
		c.hasQuery = true
		name := g.free(c.name + "Params")
		var s strings.Builder
		fmt.Fprintf(&s, "// %s are the filters of [Client.%s]. Nil omits all of them.\ntype %s struct {\n", name, c.name, name)
		path.WriteString("\tif params != nil {\n")
		for _, q := range query {
			f := camel(q.Name)
			t := g.typeOf(q.Schema, c.name+f, true)
			typ := t.name
			line := ""
			switch {
			case t.kind == kSlice:
				line = fmt.Sprintf("for _, v := range params.%s {\n\t\t\tp.Str(%q, string(v))\n\t\t}", f, q.Name)
			case t.kind == kString && t.name == "string":
				line = fmt.Sprintf("p.Str(%q, params.%s)", q.Name, f)
			case t.kind == kString:
				line = fmt.Sprintf("p.Str(%q, string(params.%s))", q.Name, f)
			case t.kind == kTime:
				line = fmt.Sprintf("p.Time(%q, params.%s)", q.Name, f)
			case t.kind == kBool:
				typ, line = "*bool", fmt.Sprintf("p.Bool(%q, params.%s)", q.Name, f)
			case t.kind == kInt || t.kind == kFloat:
				typ, line = "*int", fmt.Sprintf("p.Int(%q, params.%s)", q.Name, f)
			default:
				typ, line = "string", fmt.Sprintf("p.Str(%q, params.%s)", q.Name, f)
			}
			fmt.Fprintf(&s, "\t%s %s\n", f, typ)
			path.WriteString("\t\t" + line + "\n")
		}
		s.WriteString("}\n")
		path.WriteString("\t}\n")
		g.decls[name] = s.String()
		c.args = append(c.args, "params *"+name)
		c.testArgs = append(c.testArgs, "fill[*"+name+"](t)")
	}
	if quirks.RawBody[op.ID] {
		c.raw = true
		c.args = append(c.args, "file "+g.sup+"File")
		c.testArgs = append(c.testArgs, "testFile()")
	}
	if c.hasFile {
		c.args = append(c.args, "files ..."+g.sup+"File")
	}
	c.path = path.String()

	// Response: the first 2xx with content.
	for _, code := range slices.Sorted(maps.Keys(op.Responses)) {
		if code[0] != '2' {
			continue
		}
		for _, ct := range slices.Sorted(maps.Keys(op.Responses[code].Content)) {
			if c.result != "" {
				continue
			}
			if ct != "application/json" {
				c.result = "io.ReadCloser"
				continue
			}
			t := g.typeOf(op.Responses[code].Content[ct].Schema, c.name+"Result", false)
			c.result, c.resultKind = t.name, t.kind
		}
	}
	return c
}

func (g *gen) write(b *strings.Builder, c *call) {
	op := c.op
	major := ""
	if c.majorName != "" {
		major = fmt.Sprintf(", Major: %q", c.majorName)
	}
	if c.ids != 0 {
		major += fmt.Sprintf(", IDs: %#b", c.ids)
	}
	fmt.Fprintf(b, "var op%s = %sOperation{ID: %q, Method: %q, Route: %q%s}\n\n", c.name, g.sup, op.ID, op.method, op.path, major)
	fmt.Fprintf(b, "// %s: %s %s", c.name, op.method, op.path)
	if who := auth(op); who != "" {
		fmt.Fprintf(b, " · Auth: %s", who)
	}
	b.WriteString("\n")
	if c.result == "io.ReadCloser" {
		b.WriteString("// The caller must close the response.\n")
	}
	if op.Deprecated {
		b.WriteString("//\n// Deprecated: marked as deprecated in the spec.\n")
	}
	args := strings.Join(append([]string{"ctx context.Context"}, c.args...), ", ")
	ret := "error"
	pointer := c.resultKind == kStruct
	if c.result != "" {
		ret = "(" + c.result + ", error)"
		if pointer {
			ret = "(*" + c.result + ", error)"
		}
	}
	fmt.Fprintf(b, "func (c *Client) %s(%s) %s {\n%s", c.name, args, ret, c.path)
	req := fmt.Sprintf("&%sRequest{Op: &op%s, Path: p.String()", g.sup, c.name)
	if c.major != "" {
		req += ", Major: " + c.major
	}
	if c.body != "" {
		req += ", Body: body"
	}
	if c.empty {
		req += ", Body: struct{}{}"
	}
	if c.form {
		req += ", Form: true"
	}
	if quirks.RawBody[op.ID] {
		c.raw = true
		c.args = append(c.args, "file "+g.sup+"File")
		c.testArgs = append(c.testArgs, "testFile()")
	}
	if c.hasFile {
		req += ", Files: files"
	}
	if c.raw {
		req += ", Files: []" + g.sup + "File{file}, Raw: true"
	}
	if c.result == "" {
		fmt.Fprintf(b, "\treturn c.Do(ctx, %s})\n}\n\n", req)
		return
	}
	fmt.Fprintf(b, "\tvar out %s\n", c.result)
	if pointer {
		fmt.Fprintf(b, "\tif err := c.Do(ctx, %s, Out: &out}); err != nil {\n\t\treturn nil, err\n\t}\n\treturn &out, nil\n}\n\n", req)
		return
	}
	fmt.Fprintf(b, "\terr := c.Do(ctx, %s, Out: &out})\n\treturn out, err\n}\n\n", req)
}

func (g *gen) deref(s *Schema) *Schema {
	s, _ = g.split(s)
	for s.Ref != "" {
		s, _ = g.split(g.spec.Components.Schemas[refName(s.Ref)])
	}
	return s
}

func auth(op *Op) string {
	labels := map[string]string{"botToken": "Bot", "sessionToken": "User", "oauth2Token": "OAuth2", "adminApiKey": "Admin"}
	var out []string
	for _, k := range []string{"botToken", "sessionToken", "oauth2Token", "adminApiKey"} {
		if slices.ContainsFunc(op.Security, func(m map[string][]string) bool { _, ok := m[k]; return ok }) {
			out = append(out, labels[k])
		}
	}
	return strings.Join(out, ", ")
}

func (g *gen) testTable() []byte {
	var body strings.Builder
	body.WriteString("var allCalls = []specCall{\n")
	for _, op := range g.ops {
		saved := maps.Clone(g.decls)
		c := g.call(op)
		g.decls = saved // call named the params types a second time
		args := strings.ReplaceAll(strings.Join(append([]string{"ctx"}, c.testArgs...), ", "), "2](t)", "](t)")
		if c.hasFile {
			args += ", testFiles()..."
		}
		if c.result == "" {
			fmt.Fprintf(&body, "\t{&op%s, %q, func(ctx context.Context, t *testing.T, c *Client) (any, error) { return nil, c.%s(%s) }},\n", c.name, c.name, c.name, args)
		} else {
			fmt.Fprintf(&body, "\t{&op%s, %q, func(ctx context.Context, t *testing.T, c *Client) (any, error) { return c.%s(%s) }},\n", c.name, c.name, c.name, args)
		}
	}
	body.WriteString("}\n")
	var b bytes.Buffer
	b.WriteString("// Code generated by internal/gen. DO NOT EDIT.\n\npackage " + g.pkg + "\n\nimport (\n\t\"context\"\n\t\"testing\"\n")
	if strings.Contains(body.String(), "rest.") {
		b.WriteString("\n\t\"github.com/aethuel/fluxergo/rest\"\n")
	}
	b.WriteString(")\n\n" + body.String())
	return b.Bytes()
}

// --- Names ---

var initialisms = map[string]string{"id": "ID", "ids": "IDs", "url": "URL", "urls": "URLs", "uri": "URI", "uris": "URIs", "ip": "IP", "ips": "IPs", "api": "API",
	"nsfw": "NSFW", "mfa": "MFA", "sso": "SSO", "totp": "TOTP", "sms": "SMS", "http": "HTTP", "html": "HTML", "json": "JSON", "dm": "DM", "dms": "DMs", "afk": "AFK",
	"rtc": "RTC", "tts": "TTS", "acl": "ACL", "acls": "ACLs", "dsa": "DSA", "gif": "GIF", "gifs": "GIFs", "smtp": "SMTP", "csam": "CSAM", "webauthn": "WebAuthn", "sha256": "SHA256"}

func camel(s string) string {
	words := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	var b strings.Builder
	for _, w := range words {
		low := strings.ToLower(w)
		switch {
		case initialisms[low] != "":
			b.WriteString(initialisms[low])
		case w == strings.ToUpper(w): // KICK_MEMBERS
			b.WriteString(upper(low))
		default:
			b.WriteString(upper(w))
		}
	}
	out := b.String()
	if out == "" || out[0] >= '0' && out[0] <= '9' {
		out = "N" + out
	}
	return out
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func lower(s string) string {
	switch s {
	case "Type":
		return "kind"
	case "ID":
		return "id"
	}
	i := 0
	for i < len(s) && s[i] >= 'A' && s[i] <= 'Z' {
		i++
	}
	if i > 1 && i < len(s) {
		i--
	}
	out := strings.ToLower(s[:i]) + s[i:]
	if slices.Contains([]string{"p", "c", "ctx", "body", "params", "files", "out", "err"}, out) {
		out += "Arg"
	}
	return out
}

func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s[:len(s)-1]
	}
	return s + "Item"
}

// The spec's descriptions are AGPL-licensed and are not copied into the code.
// Only these IDs get their own rate limits on the server, everything else counts per account.
var majors = map[string]bool{"guild_id": true, "channel_id": true, "webhook_id": true, "stream_key": true, "invite_code": true}
