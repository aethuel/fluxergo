package fluxer

import (
	"bytes"
	"errors"
)

// All fields point into the read buffer.
type frame struct {
	Op   int
	Seq  int64
	Type []byte
	Data []byte
}

var errFrame = errors.New("fluxer: invalid gateway message")

// Reads only the envelope, without allocating. d is decoded once someone needs it.
func parseFrame(data []byte) (f frame, err error) {
	ok := members(data, func(name, value []byte) {
		switch string(name) {
		case "op":
			f.Op = int(number(value))
		case "s":
			f.Seq = number(value)
		case "t":
			f.Type = unquote(value)
		case "d":
			f.Data = value
		}
	})
	if !ok {
		return f, errFrame
	}
	return f, nil
}

// null and anything invalid yields 0.
func number(v []byte) (n int64) {
	for _, c := range v {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int64(c-'0')
	}
	return n
}

func unquote(v []byte) []byte {
	if len(v) < 2 || v[0] != '"' {
		return nil
	}
	return v[1 : len(v)-1]
}

// Names and values are slices of data; nested values are not validated.
func members(data []byte, fn func(name, value []byte)) bool {
	i := skipSpace(data, 0)
	if i >= len(data) || data[i] != '{' {
		return false
	}
	i = skipSpace(data, i+1)
	if i < len(data) && data[i] == '}' {
		return true
	}
	for {
		if i >= len(data) || data[i] != '"' {
			return false
		}
		end := skipString(data, i)
		if end < 0 {
			return false
		}
		name := data[i+1 : end-1]
		i = skipSpace(data, end)
		if i >= len(data) || data[i] != ':' {
			return false
		}
		i = skipSpace(data, i+1)
		end = skipValue(data, i)
		if end <= i {
			return false
		}
		fn(name, data[i:end])
		i = skipSpace(data, end)
		if i >= len(data) {
			return false
		}
		switch data[i] {
		case ',':
			i = skipSpace(data, i+1)
		case '}':
			return true
		default:
			return false
		}
	}
}

func skipSpace(d []byte, i int) int {
	for i < len(d) && (d[i] == ' ' || d[i] == '\n' || d[i] == '\t' || d[i] == '\r') {
		i++
	}
	return i
}

// i points to the opening quote, the result past the closing one (or -1).
func skipString(d []byte, i int) int {
	for i++; ; {
		n := bytes.IndexByte(d[i:], '"')
		if n < 0 {
			return -1
		}
		i += n
		escapes := 0
		for d[i-1-escapes] == '\\' {
			escapes++
		}
		i++
		if escapes%2 == 0 {
			return i
		}
	}
}

func skipValue(d []byte, i int) int {
	depth := 0
	for i < len(d) {
		switch d[i] {
		case '"':
			if i = skipString(d, i); i < 0 {
				return -1
			}
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i // end of a number, true, false or null
			}
			depth--
			if depth == 0 {
				return i + 1
			}
		case ',', ' ', '\n', '\t', '\r':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}

// Events with the same key run in order: per guild, otherwise per channel. 0: everything else.
func laneKey(f frame) uint64 {
	var guild, channel, id int64
	members(f.Data, func(name, v []byte) {
		switch string(name) {
		case "guild_id":
			guild = number(unquote(v))
		case "channel_id":
			channel = number(unquote(v))
		case "id":
			id = number(unquote(v))
		case "stream_key": // guild:<guild>:<channel>:<user> or call:<channel>:<user>
			parts := bytes.Split(unquote(v), []byte(":"))
			switch {
			case len(parts) == 4:
				guild = number(parts[1])
			case len(parts) == 3:
				channel = number(parts[1])
			}
		}
	})
	switch {
	case guild != 0:
		return uint64(guild)
	case bytes.HasPrefix(f.Type, []byte("GUILD_")):
		return uint64(id)
	}
	return uint64(channel)
}
