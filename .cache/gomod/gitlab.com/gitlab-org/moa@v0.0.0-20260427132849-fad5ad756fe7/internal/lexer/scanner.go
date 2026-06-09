package lexer

import (
	"io"
	"unicode"
	"unicode/utf8"
)

type TokenType int

func (tt TokenType) String() string {
	return tokenNames[tt]
}

const (
	Error TokenType = iota
	EOF
	Reserved

	// types & identifiers
	Ident
	Number
	String
	Null
	True
	False

	// nested expressions
	OpenExpr
	CloseExpr
	Template

	// logical operators
	Equal
	NotEqual
	And
	Or
	LessThanEqual
	LessThan
	GreaterThanEqual
	GreaterThan
	Not

	// arithmetic operators
	Add
	Subtract
	Multiply
	Divide
	Modulo

	// punctuation
	OpenParenthesis
	CloseParenthesis
	OpenBracket
	CloseBracket
	OpenBrace
	CloseBrace
	Colon
	Comma
	Dot
	Pipe
)

const (
	openExprTag  = "${{"
	closeExprTag = "}}"
)

var (
	tokenNames = []string{
		Error:            "error",
		EOF:              "eof",
		Number:           "number",
		String:           "string",
		Ident:            "ident",
		Null:             "null",
		True:             "true",
		False:            "false",
		Reserved:         "reserved",
		OpenExpr:         openExprTag,
		CloseExpr:        closeExprTag,
		Template:         "template",
		Equal:            "==",
		NotEqual:         "!=",
		And:              "&&",
		Or:               "||",
		LessThanEqual:    "<=",
		LessThan:         "<",
		GreaterThanEqual: ">=",
		GreaterThan:      ">",
		Not:              "!",
		Add:              "+",
		Subtract:         "-",
		Multiply:         "*",
		Divide:           "/",
		Modulo:           "%",
		OpenParenthesis:  "(",
		CloseParenthesis: ")",
		OpenBracket:      "[",
		CloseBracket:     "]",
		OpenBrace:        "{",
		CloseBrace:       "}",
		Colon:            ":",
		Comma:            ",",
		Dot:              ".",
		Pipe:             "|",
	}

	reserved = map[string]struct{}{
		"array": {}, "as": {}, "break": {}, "case": {}, "const": {},
		"continue": {}, "default": {}, "else": {}, "fallthrough": {},
		"float": {}, "for": {}, "func": {}, "function": {}, "goto": {},
		"if": {}, "import": {}, "in": {}, "int": {}, "let": {}, "loop": {},
		"map": {}, "namespace": {}, "number": {}, "object": {}, "package": {},
		"range": {}, "return": {}, "string": {}, "struct": {}, "switch": {},
		"type": {}, "var": {}, "void": {}, "while": {},
	}
)

type Option func(*Scanner)

type Scanner struct {
	r io.RuneScanner

	idx int64
	buf []byte

	current Token
	next    Token

	// handle expressions in template strings
	expr       int   // track open expressions
	expectExpr bool  // track when Scan() should return an OpenExpr
	brace      []int // track open braces

	// options
	isInteropMode bool
}

type Token struct {
	Type   TokenType
	Offset int64
	Length int64
	Lexeme string
}

// NewScanner returns a new scanner.
func NewScanner(r io.RuneScanner, options ...Option) *Scanner {
	s := &Scanner{brace: make([]int, 1, 10)}
	s.Reset(r, options...)

	return s
}

// Reset resets the scanner.
func (s *Scanner) Reset(r io.RuneScanner, options ...Option) {
	s.r = r
	s.buf = s.buf[:0]
	s.idx = 0
	s.current = Token{Type: EOF}
	s.next = Token{}

	s.expr = 0
	s.expectExpr = false
	s.brace = s.brace[:1]
	clear(s.brace)

	s.isInteropMode = false

	for _, opt := range options {
		opt(s)
	}

	s.Scan()
}

// Scan returns the next token.
func (s *Scanner) Scan() Token {
	if s.r == nil {
		return s.current
	}

	s.current = s.next
	s.next.Type = s.scan()
	s.next.Lexeme = string(s.buf)
	s.next.Length = int64(utf8.RuneCount(s.buf))
	s.next.Offset = max(0, s.idx-s.next.Length)

	return s.current
}

// Peek peeks the next token.
func (s *Scanner) Peek() Token {
	return s.next
}

// Token returns the current token.
func (s *Scanner) Token() Token {
	return s.current
}

func (s *Scanner) scan() TokenType {
	s.buf = s.buf[:0]

	if s.expectExpr {
		return s.handleOpenExpr()
	}

	if s.current.Type == CloseExpr {
		return s.scanString(s.isInteropMode && s.expr == 0)
	}

	if s.isInteropMode && s.idx == 0 {
		if s.peek() == -1 {
			return EOF
		}
		return s.scanString(true)
	}

	// ignore whitespace, keeping the first non-space rune
	r := s.read()
	for unicode.IsSpace(r) {
		r = s.read()
	}

	// put back the non-space rune for the scan functions to consume
	s.unread()
	switch r {
	case -1:
		return EOF
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9', '.':
		return s.scanNumber()
	case '\'', '"':
		return s.scanString(false)
	case '=':
		return s.scanDigraphOp('=', Equal)
	case '!':
		return s.scanMonoOrDigraphOp(Not, '=', NotEqual)
	case '|':
		return s.scanMonoOrDigraphOp(Pipe, '|', Or)
	case '&':
		return s.scanDigraphOp('&', And)
	case '<':
		return s.scanMonoOrDigraphOp(LessThan, '=', LessThanEqual)
	case '>':
		return s.scanMonoOrDigraphOp(GreaterThan, '=', GreaterThanEqual)
	case '+':
		return s.scanMonographOp(Add)
	case '-':
		return s.scanMonographOp(Subtract)
	case '*':
		return s.scanMonographOp(Multiply)
	case '/':
		return s.scanMonographOp(Divide)
	case '%':
		return s.scanMonographOp(Modulo)
	case '(':
		return s.scanMonographOp(OpenParenthesis)
	case ')':
		return s.scanMonographOp(CloseParenthesis)
	case '[':
		return s.scanMonographOp(OpenBracket)
	case ']':
		return s.scanMonographOp(CloseBracket)
	case '{':
		return s.scanBrace(OpenBrace)
	case '}':
		return s.scanBrace(CloseBrace)

	case ':':
		return s.scanMonographOp(Colon)
	case ',':
		return s.scanMonographOp(Comma)
	default:
		if r == '_' || unicode.IsLetter(r) {
			return s.scanIdent()
		}
		s.buf = utf8.AppendRune(s.buf, s.read())
		return Error
	}
}

func (s *Scanner) read() rune {
	ch, _, err := s.r.ReadRune()
	s.idx++
	if err != nil {
		return -1
	}

	return ch
}

func (s *Scanner) unread() {
	_ = s.r.UnreadRune()
	s.idx--
}

func (s *Scanner) peek() rune {
	r := s.read()
	s.unread()

	return r
}

func isIdent(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isNumber(r rune) bool {
	return '0' <= r && r <= '9'
}

func (s *Scanner) handleOpenExpr() TokenType {
	s.expectExpr = false

	s.expr++
	s.brace = append(s.brace, 0)
	s.idx += int64(len(openExprTag))
	s.buf = append(s.buf, openExprTag...)

	return OpenExpr
}

func (s *Scanner) handleCloseExpr() TokenType {
	s.expr--
	s.brace = s.brace[:len(s.brace)-1]
	s.buf = utf8.AppendRune(s.buf, s.read())

	return CloseExpr
}

func (s *Scanner) scanDigraphOp(next rune, typ TokenType) TokenType {
	s.buf = utf8.AppendRune(s.buf, s.read())
	if s.peek() == next {
		s.buf = utf8.AppendRune(s.buf, s.read())
		return typ
	}
	s.buf = utf8.AppendRune(s.buf, s.read())
	return Error
}

func (s *Scanner) scanMonoOrDigraphOp(monoTyp TokenType, next rune, diTyp TokenType) TokenType {
	s.buf = utf8.AppendRune(s.buf, s.read())
	if s.peek() == next {
		s.buf = utf8.AppendRune(s.buf, s.read())
		return diTyp
	}
	return monoTyp
}

func (s *Scanner) scanMonographOp(typ TokenType) TokenType {
	s.buf = utf8.AppendRune(s.buf, s.read())
	return typ
}

func (s *Scanner) scanBrace(typ TokenType) TokenType {
	s.buf = utf8.AppendRune(s.buf, s.read())

	switch typ {
	case OpenBrace:
		s.brace[s.expr]++
		return OpenBrace

	case CloseBrace:
		if s.brace[s.expr] == 0 && s.expr > 0 && s.peek() == '}' {
			return s.handleCloseExpr()
		}

		s.brace[s.expr]--
		if s.brace[s.expr] < 0 {
			break
		}
		return CloseBrace
	}

	return Error
}

func (s *Scanner) scanNumber() TokenType {
	dot := false
	e := false

	for {
		r := s.peek()

		switch {
		case r == '.' && !e:
			if dot {
				break
			}
			s.buf = utf8.AppendRune(s.buf, s.read())
			dot = true
			continue

		case (r == 'E' || r == 'e') && !e:
			if l := len(s.buf); l == 0 || (l == 1 && dot) {
				break // No digits before e, so this isn't a number
			}

			e = true
			s.buf = utf8.AppendRune(s.buf, s.read())
			switch s.peek() {
			case '-', '+':
				s.buf = utf8.AppendRune(s.buf, s.read())
			}
			continue

		case isNumber(r):
			s.buf = utf8.AppendRune(s.buf, s.read())
			continue
		}

		break
	}

	if len(s.buf) == 1 && dot {
		return Dot
	}

	return Number
}

func (s *Scanner) scanString(interOpMode bool) TokenType {
	var terminating rune

	if !interOpMode {
		// a string must start with " or ', but when closing a template, we assume
		// ", because you can only open a template with "
		if s.current.Type == CloseExpr {
			terminating = '"'
		} else {
			terminating = s.read()
			s.buf = utf8.AppendRune(s.buf, terminating)
		}
	}

	var idx int
	for {
		r := s.read()
		switch {
		case r == -1:
			s.unread()
			if idx > 0 {
				s.buf = append(s.buf, openExprTag[0:idx]...)
			}
			if interOpMode {
				return Template
			}
			return Error

		case r == terminating:
			s.buf = utf8.AppendRune(s.buf, terminating)
			if s.current.Type == CloseExpr {
				return Template
			}

			return String

		case r == '\\':
			p := s.peek()

			if p == terminating || p == '\\' || p == '$' {
				s.buf = utf8.AppendRune(s.buf, r)
				s.buf = utf8.AppendRune(s.buf, s.read())
				continue
			}

		case terminating != '\'' && byte(r) == openExprTag[idx]:
			idx++
			if idx == len(openExprTag) {
				s.idx -= int64(len(openExprTag))
				s.expectExpr = true

				// if template string is empty, move to OpenExpr
				if !interOpMode && len(s.buf) == 0 {
					return s.handleOpenExpr()
				}

				return Template
			}
			continue

		case idx > 0:
			s.buf = append(s.buf, openExprTag[0:idx]...)
			idx = 0
		}

		s.buf = utf8.AppendRune(s.buf, r)
	}
}

func (s *Scanner) scanIdent() TokenType {
	for isIdent(s.peek()) {
		s.buf = utf8.AppendRune(s.buf, s.read())
	}

	lexeme := string(s.buf)
	switch lexeme {
	case "null":
		return Null
	case "true":
		return True
	case "false":
		return False
	}

	if _, ok := reserved[lexeme]; ok {
		return Reserved
	}

	return Ident
}

func WithInteroperabilityMode() Option {
	return func(scanner *Scanner) {
		scanner.isInteropMode = true
	}
}
