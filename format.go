package fluxer

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Text for messages. Users, channels, roles and emojis turn into the right text by themselves: fmt.Sprint("Hello ", user).

// UserMention mentions a user.
func UserMention(id Snowflake) string { return "<@" + string(id) + ">" }

// ChannelMention links a channel.
func ChannelMention(id Snowflake) string { return "<#" + string(id) + ">" }

// RoleMention mentions a role.
func RoleMention(id Snowflake) string { return "<@&" + string(id) + ">" }

// FormatEmoji shows an emoji: one of a guild with its ID, or one like 👍 without.
func FormatEmoji(id Snowflake, name string, animated bool) string {
	if id == "" {
		return name
	}
	if name == "" {
		name = "_"
	}
	if animated {
		return "<a:" + name + ":" + string(id) + ">"
	}
	return "<:" + name + ":" + string(id) + ">"
}

// TimestampStyle is how Time shows a time.
type TimestampStyle string

// TimestampStyles are the possible ways. Everybody sees them in their own language and time zone.
var TimestampStyles = struct {
	ShortTime, MediumTime, ShortDate, LongDate, LongDateShortTime, FullDateShortTime, ShortDateShortTime, ShortDateMediumTime, RelativeTime TimestampStyle
}{
	ShortTime:           "t", // 16:20
	MediumTime:          "T", // 16:20:30
	ShortDate:           "d", // 20/04/2026
	LongDate:            "D", // April 20, 2026
	LongDateShortTime:   "f", // April 20, 2026 at 16:20
	FullDateShortTime:   "F", // Monday, April 20, 2026 at 16:20
	ShortDateShortTime:  "s", // 20/04/2026, 16:20
	ShortDateMediumTime: "S", // 20/04/2026, 16:20:30
	RelativeTime:        "R", // 2 months ago
}

// Time shows a time that every reader sees in their own time zone, see TimestampStyles.
func Time(t time.Time, style ...TimestampStyle) string {
	if s := first(style); s != "" {
		return fmt.Sprintf("<t:%d:%s>", t.Unix(), s)
	}
	return fmt.Sprintf("<t:%d>", t.Unix())
}

var (
	// Links stay as they are, otherwise they would lead somewhere else.
	formatting = regexp.MustCompile("https?://[\\pL\\pN.-]+(?::\\d+)?(?:[/?#][^\\s<>|`\"]*)?|(?m:^ *\\d+\\. )|[-\\\\*_~`|<>#\\[\\]@:]")
	everyone   = strings.NewReplacer("@everyone", `\@everyone`, "@here", `\@here`)
)

// EscapeMarkdown shows text from somebody else as it is, without formatting. To be sure that it notifies nobody, also set
// MessageOptions.AllowedMentions.
func EscapeMarkdown(text string) string {
	return formatting.ReplaceAllStringFunc(text, func(s string) string {
		switch {
		case strings.HasPrefix(s, "http"):
			return everyone.Replace(s)
		case strings.HasSuffix(s, ". "): // the beginning of a numbered list
			return strings.TrimSuffix(s, ". ") + `\. `
		}
		return `\` + s
	})
}

// Bold makes the text bold.
func Bold(text string) string { return "**" + text + "**" }

// Italic slants the text.
func Italic(text string) string { return "*" + text + "*" }

// Underline underlines the text.
func Underline(text string) string { return "__" + text + "__" }

// Strikethrough crosses the text out.
func Strikethrough(text string) string { return "~~" + text + "~~" }

// Heading shows a line as a heading. Level 1 is the largest and 4 the smallest, without one it is 1.
func Heading(text string, level ...int) string {
	return strings.Repeat("#", min(max(first(level), 1), 4)) + " " + text
}

// Subtext shows a line small and gray.
func Subtext(text string) string { return "-# " + text }

// Quote shows the text, with all its lines, as a quote.
func Quote(text string) string { return "> " + strings.ReplaceAll(text, "\n", "\n> ") }

// BlockQuote shows the text and everything after it in the message as a quote.
func BlockQuote(text string) string { return ">>> " + text }

// UnorderedList shows every item in a line of its own, with a dot in front: UnorderedList([]string{"one", "two"}). In an []any,
// a list between the items becomes a list below the one before.
func UnorderedList[T any](items []T) string {
	return lines(items, "", func(int) string { return "- " })
}

// OrderedList is like UnorderedList, but with numbers. They begin with start, without it with 1.
func OrderedList[T any](items []T, start ...int) string {
	from := max(first(start), 1)
	return lines(items, "", func(i int) string { return strconv.Itoa(from+i) + ". " })
}

func lines[T any](items []T, indent string, mark func(int) string) string {
	var out []string
	n := 0
	for _, item := range items {
		switch item := any(item).(type) {
		case []string:
			out = append(out, lines(item, indent+"  ", mark))
		case []any:
			out = append(out, lines(item, indent+"  ", mark))
		default:
			out = append(out, indent+mark(n)+fmt.Sprint(item))
			n++
		}
	}
	return strings.Join(out, "\n")
}

// Spoiler hides the text until somebody clicks it.
func Spoiler(text string) string { return "||" + text + "||" }

// Fluxer takes these out of every message. Marks on both sides of one would become a longer row.
var removed = strings.NewReplacer("\f", "", "\u202e", "")

// InlineCode shows text as code within a line.
func InlineCode(text string) string {
	text = removed.Replace(text)
	mark := "`"
	if strings.HasSuffix(text, `\`) { // Fluxer would skip a single mark behind it
		mark = "``"
	}
	for strings.Contains(text, mark) { // it ends at the same number of them as at the beginning
		mark += "`"
	}
	if strings.Contains(text, "`") {
		text = " " + text + " "
	}
	return mark + text + mark
}

// CodeBlock shows text as a block of code. The language can be empty, otherwise for example "go".
func CodeBlock(language, text string) string {
	text = removed.Replace(text)
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + language + "\n" + text + "\n" + fence
}

// Hyperlink shows text that leads to an address.
func Hyperlink(text, address string) string { return "[" + text + "](" + address + ")" }

// HideLinkEmbed shows an address without a preview below the message.
func HideLinkEmbed(address string) string { return "<" + address + ">" }

// Faces are little pictures made of letters.
var Faces = struct{ Shrug, Tableflip, Unflip string }{`¯\_(ツ)_/¯`, "(╯°□°)╯︵ ┻━┻", "┬─┬ノ( º _ ºノ)"}
