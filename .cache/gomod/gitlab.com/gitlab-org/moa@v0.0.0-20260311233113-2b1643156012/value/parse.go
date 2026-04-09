package value

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

var (
	errStringNotTerminating = errors.New("string not terminating")
	errInvalidEscape        = errors.New("invalid escape")
	errInvalidNumber        = errors.New("invalid number")
)

// ParseNumber parses a string number and returns a Value with of kind Number.
func ParseNumber(v string) (Value, error) {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return null, errInvalidNumber
	}

	return Value{kind: NumberKind, v: f}, nil
}

// ParseString parses a literal string. It's similar to strconv.Unquote.
func ParseString(v string) (Value, error) {
	if len(v) < 2 {
		return null, errStringNotTerminating
	}

	mode := v[0]
	if v[len(v)-1] != mode || mode != '"' && mode != '\'' {
		return null, errStringNotTerminating
	}

	quote := false
	var sb strings.Builder

	str := v[1 : len(v)-1]
	i := 0
	for i < len(str) {
		r, size := utf8.DecodeRuneInString(str[i:])

		switch {
		case quote && mode == '"':
			switch r {
			case 'a':
				sb.WriteByte('\a')
			case 'b':
				sb.WriteByte('\b')
			case 'f':
				sb.WriteByte('\f')
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case 'v':
				sb.WriteByte('\v')
			case '\\':
				sb.WriteByte('\\')
			case '"':
				sb.WriteByte('"')
			case '/':
				sb.WriteByte('/')
			case '$':
				if !strings.HasPrefix(str[i+size:], "{{") {
					return null, fmt.Errorf("%w: \\%v", errInvalidEscape, string(r))
				}
				sb.WriteByte('$')
			case 'u': // parse \uXXXX
				rr := uXXXX(str[i-1:])
				if rr < 0 {
					return null, fmt.Errorf("%w: \\%v", errInvalidEscape, str[i:])
				}
				size += 4

				if utf16.IsSurrogate(rr) {
					rr1 := uXXXX(str[i+size:])
					if dec := utf16.DecodeRune(rr, rr1); dec != unicode.ReplacementChar {
						sb.WriteRune(dec)
						size += 6
						break
					}
					return null, fmt.Errorf("%w: \\%v", errInvalidEscape, str[i:i+size])
				}

				sb.WriteRune(rr)

			default:
				return null, fmt.Errorf("%w: \\%v", errInvalidEscape, string(r))
			}
			quote = false

		case quote && mode == '\'':
			switch r {
			case '\\':
				sb.WriteByte('\\')
			case '\'':
				sb.WriteByte('\'')
			default:
				return null, fmt.Errorf("%w: \\%v", errInvalidEscape, string(r))
			}
			quote = false

		case r == '\\':
			quote = true

		default:
			sb.WriteRune(r)
		}

		i += size
	}

	return String(sb.String()), nil
}

func uXXXX(s string) rune {
	if len(s) < 6 || s[0] != '\\' || s[1] != 'u' {
		return -1
	}

	var r rune
	for i := 2; i < 6; i++ {
		c := s[i]
		var digit byte
		switch {
		case '0' <= c && c <= '9':
			digit = c - '0'
		case 'a' <= c && c <= 'f':
			digit = c - 'a' + 10
		case 'A' <= c && c <= 'F':
			digit = c - 'A' + 10
		default:
			return -1
		}
		r = (r << 4) | rune(digit)
	}

	return r
}
