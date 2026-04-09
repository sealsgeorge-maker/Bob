package parser

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/internal/lexer"
	"gitlab.com/gitlab-org/moa/value"
)

type Option func(*Parser)

type Parser struct {
	s *lexer.Scanner

	err error
	eof bool

	isInteropMode bool
}

type Error struct {
	Off      int64
	Len      int64
	Type     lexer.TokenType
	Err      error
	Expected []lexer.TokenType
}

func (e Error) Offset() int64 {
	return e.Off
}

func (e Error) Length() int64 {
	return e.Len
}

func (e Error) Unwrap() error {
	return e.Err
}

func (e Error) Error() string {
	return fmt.Sprintf("parser: %v at %d:%d", e.Err, e.Off, e.Len)
}

func New(input string, options ...Option) *Parser {
	return NewReader(strings.NewReader(input), options...)
}

func NewReader(r io.Reader, options ...Option) *Parser {
	rs, ok := r.(io.RuneScanner)
	if !ok {
		rs = bufio.NewReader(r)
	}

	p := &Parser{}
	for _, opt := range options {
		opt(p)
	}

	if p.isInteropMode {
		p.s = lexer.NewScanner(rs, lexer.WithInteroperabilityMode())
	} else {
		p.s = lexer.NewScanner(rs)
	}

	return p
}

func (p *Parser) Parse() (ast.Expr, error) {
	if p.eof {
		return nil, io.EOF
	}

	if p.isInteropMode && p.is(lexer.EOF) {
		p.eof = true
		return &ast.Literal{
			Position: ast.Position{Off: 0, Len: 0},
			Value:    value.String(""),
		}, nil
	}

	expr := p.expression(1)

	p.eof = p.is(lexer.EOF) || p.is(lexer.Error)
	if p.eof {
		p.match(lexer.EOF)
	}

	return expr, p.err
}

func (p *Parser) expression(precedence int) ast.Expr {
	expr := p.unary()

	for p.err == nil {
		op := p.binaryOperator()
		if op.Precedence() < precedence {
			break
		}

		p.match(p.peek())

		pos := p.pos()
		rhs := p.expression(op.Precedence() + 1)

		expr = &ast.Binary{Position: pos, Op: op, LHS: expr, RHS: rhs}
	}

	return expr
}

func (p *Parser) unary() ast.Expr {
	switch p.peek() {
	case lexer.Subtract:
		p.match(lexer.Subtract)
		return &ast.Unary{Position: p.pos(), Op: ast.Subtract, RHS: p.unary()}

	case lexer.Add:
		p.match(lexer.Add)
		return &ast.Unary{Position: p.pos(), Op: ast.Add, RHS: p.unary()}

	case lexer.Not:
		p.match(lexer.Not)
		return &ast.Unary{Position: p.pos(), Op: ast.Not, RHS: p.unary()}

	case lexer.Null:
		p.match(lexer.Null)
		return &ast.Literal{Position: p.pos(), Value: value.Null()}

	case lexer.True:
		p.match(lexer.True)
		return &ast.Literal{Position: p.pos(), Value: value.Bool(true)}

	case lexer.False:
		p.match(lexer.False)
		return &ast.Literal{Position: p.pos(), Value: value.Bool(false)}

	case lexer.String:
		raw := p.match(lexer.String)
		str, err := value.ParseString(raw)
		if err != nil {
			return p.error(p.s.Token(), fmt.Errorf("parsing string: %w", err))
		}

		return &ast.Literal{Position: p.pos(), Value: str}

	case lexer.Number:
		raw := p.match(lexer.Number)
		num, err := value.ParseNumber(raw)
		if err != nil {
			return p.error(p.s.Token(), fmt.Errorf("parsing number: %w", err))
		}

		return &ast.Literal{Position: p.pos(), Value: num}

	case lexer.OpenBracket:
		return p.postfix(p.array())

	case lexer.OpenBrace:
		return p.postfix(p.object())

	case lexer.OpenParenthesis:
		return p.postfix(p.paren())

	case lexer.Ident:
		return p.postfix(&ast.Ident{Name: p.match(lexer.Ident), Position: p.pos()})

	case lexer.Template:
		return p.template()

	default:
		if strings.HasPrefix(p.s.Peek().Lexeme, "$") {
			// lexer.OpenExpr is only scanned inside of string literals, so if we get an
			// error token with $, we can provide a better contextual error.
			return p.error(p.s.Peek(), fmt.Errorf("template expression can only appear in strings"))
		}
		return p.error(p.s.Peek(), fmt.Errorf("expecting unary expression got %v", p.s.Peek().Lexeme))
	}
}

func (p *Parser) template() ast.Expr {
	type item struct {
		token lexer.Token
		expr  []ast.Expr
	}

	var isInteropTemplate bool
	template := &ast.Template{}

	var builder []item
	for p.is(lexer.Template) {
		token := p.s.Scan()
		if len(builder) == 0 {
			// interop templates always begin with a template at position 0
			isInteropTemplate = p.pos().Off == 0 && p.isInteropMode
			p.off(&template.Position)
		}

		builder = append(builder, item{token: token})

		if !p.is(lexer.OpenExpr) {
			break
		}

		for p.is(lexer.OpenExpr) {
			p.match(lexer.OpenExpr)
			if !p.is(lexer.CloseExpr) {
				builder[len(builder)-1].expr = append(builder[len(builder)-1].expr, p.expression(1))
			}
			p.match(lexer.CloseExpr)
		}
	}

	p.len(&template.Position)

	var terminating string
	for idx, item := range builder {
		pos := ast.Position{Off: item.token.Offset, Len: item.token.Length}

		var val value.Value
		if isInteropTemplate {
			val = parseTemplateLiteral(item.token.Lexeme)
		} else {
			var str string
			switch idx {
			case 0:
				if len(item.token.Lexeme) == 0 {
					return p.error(item.token, fmt.Errorf("unexpected empty template segment"))
				}
				terminating = string(item.token.Lexeme[0])
				str = item.token.Lexeme + terminating
			case len(builder) - 1:
				str = terminating + item.token.Lexeme
			default:
				str = terminating + item.token.Lexeme + terminating
			}

			var err error
			val, err = value.ParseString(str)
			if err != nil {
				return p.error(item.token, fmt.Errorf("parsing string in template: %w", err))
			}
		}

		if val.String() != "" || isInteropTemplate && template.Len == 0 {
			template.Exprs = append(template.Exprs, &ast.Literal{Position: pos, Value: val})
		}
		template.Exprs = append(template.Exprs, item.expr...)
	}

	if isInteropTemplate && len(template.Exprs) == 1 {
		return template.Exprs[0]
	}

	return template
}

// postfix: .ident, .ident["attr"], ["attr"], [123] with (args...) for calls
func (p *Parser) postfix(expr ast.Expr) ast.Expr {
	for {
		switch p.peek() {
		case lexer.Dot:
			p.match(lexer.Dot)

			switch p.peek() {
			case lexer.Ident:
				selector := &ast.Selector{From: expr}
				p.off(&selector.Position)

				selector.Select = &ast.Literal{Value: value.String(p.match(lexer.Ident)), Position: p.pos()}
				p.len(&selector.Position)

				expr = selector

			default:
				return p.error(p.s.Peek(), nil, lexer.Ident)
			}

		case lexer.OpenBracket:
			selector := &ast.Index{From: expr}

			p.match(lexer.OpenBracket)
			p.off(&selector.Position)

			selector.Index = p.expression(1)

			p.match(lexer.CloseBracket)
			p.len(&selector.Position)

			expr = selector

		case lexer.OpenParenthesis:
			call := &ast.Call{Position: p.pos(), From: expr, Arguments: p.call()}
			p.len(&call.Position)
			expr = call

		default:
			return expr
		}
	}
}

// binaryOperator: |, ||, &&, ==, !=, <, <=, >, >=, +, -, *, /
func (p *Parser) binaryOperator() ast.Op {
	switch p.peek() {
	case lexer.Or:
		return ast.Or
	case lexer.And:
		return ast.And
	case lexer.Equal:
		return ast.Equal
	case lexer.NotEqual:
		return ast.NotEqual
	case lexer.LessThan:
		return ast.LessThan
	case lexer.LessThanEqual:
		return ast.LessThanEqual
	case lexer.GreaterThan:
		return ast.GreaterThan
	case lexer.GreaterThanEqual:
		return ast.GreaterThanEqual
	case lexer.Add:
		return ast.Add
	case lexer.Subtract:
		return ast.Subtract
	case lexer.Multiply:
		return ast.Multiply
	case lexer.Divide:
		return ast.Divide
	case lexer.Modulo:
		return ast.Modulo
	}

	return ast.Nop
}

// paren: ( expr )
func (p *Parser) paren() *ast.Parentheses {
	expr := &ast.Parentheses{}

	p.match(lexer.OpenParenthesis)
	p.off(&expr.Position)

	expr.Expr = p.expression(1)

	p.match(lexer.CloseParenthesis)
	p.len(&expr.Position)

	return expr
}

// object: { "a": "b", ident: "foo", ... }
func (p *Parser) object() ast.Expr {
	obj := &ast.Object{}

	p.match(lexer.OpenBrace)
	p.off(&obj.Position)

	for p.not(lexer.CloseBrace) {
		var key ast.Expr

		// identifiers in objects are treated as strings rather than variable identifiers,
		// this matches the behaviour of JS. To use an actual variable identifer, use:
		// { (ident): "foo" }
		switch p.peek() {
		case lexer.Ident:
			key = &ast.Literal{Value: value.String(p.match(lexer.Ident)), Position: p.pos()}
		default:
			key = p.expression(1)
		}

		p.match(lexer.Colon)
		val := p.expression(1)

		obj.Items = append(obj.Items, struct{ Key, Value ast.Expr }{Key: key, Value: val})
		if p.not(lexer.Comma) {
			break
		}
		p.match(lexer.Comma)

		// allow trailing comma
		if p.is(lexer.CloseBrace) {
			break
		}
	}

	p.match(lexer.CloseBrace)
	p.len(&obj.Position)

	return obj
}

// array: [ "a", "b", ... ]
func (p *Parser) array() ast.Expr {
	arr := &ast.Array{}

	p.match(lexer.OpenBracket)
	p.off(&arr.Position)

	for p.not(lexer.CloseBracket) {
		arr.Items = append(arr.Items, p.expression(1))

		if p.not(lexer.Comma) {
			break
		}
		p.match(lexer.Comma)

		// allow trailing comma
		if p.is(lexer.CloseBracket) {
			break
		}
	}

	p.match(lexer.CloseBracket)
	p.len(&arr.Position)

	return arr
}

// call: ( 1, 2, "c", ... )
func (p *Parser) call() []ast.Expr {
	if p.not(lexer.OpenParenthesis) {
		return nil
	}

	p.match(lexer.OpenParenthesis)

	var arguments []ast.Expr
	for p.not(lexer.CloseParenthesis) {
		arguments = append(arguments, p.expression(1))

		if p.not(lexer.Comma) {
			break
		}
		p.match(lexer.Comma)
	}

	p.match(lexer.CloseParenthesis)

	return arguments
}

func (p *Parser) off(pos *ast.Position) {
	pos.Off = p.s.Token().Offset
}

func (p *Parser) len(pos *ast.Position) {
	pos.Len = p.s.Token().Offset - pos.Off + p.s.Token().Length
}

func (p *Parser) pos() ast.Position {
	return ast.Position{
		Off: p.s.Token().Offset,
		Len: p.s.Token().Length,
	}
}

func (p *Parser) match(token lexer.TokenType) string {
	next := p.s.Scan()
	if next.Type != token {
		if token == lexer.EOF {
			p.error(p.s.Token(), nil)
			return next.Lexeme
		}
		p.error(p.s.Token(), nil, token)
	}

	return next.Lexeme
}

func (p *Parser) peek() lexer.TokenType {
	if p.err != nil {
		return lexer.Error
	}

	return p.s.Peek().Type
}

func (p *Parser) is(token lexer.TokenType) bool {
	return p.peek() == token
}

func (p *Parser) not(token lexer.TokenType) bool {
	return p.peek() != token
}

func (p *Parser) error(token lexer.Token, err error, expected ...lexer.TokenType) ast.Expr {
	if p.err != nil {
		return nil
	}

	var pErr error
	switch {
	case err != nil:
		pErr = err
	case expected == nil:
		pErr = fmt.Errorf("unexpected %v", token.Type)
	default:
		var sb strings.Builder
		for idx, expected := range expected {
			if idx != 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(expected.String())
		}

		pErr = fmt.Errorf("expected %v, got %v", sb.String(), token.Type)
	}

	p.err = &Error{
		Err:      pErr,
		Off:      token.Offset,
		Len:      token.Length,
		Type:     token.Type,
		Expected: expected,
	}

	return nil
}

// EscapeTemplate escapes a string so that it will be treated as a literal
// when parsed in interoperability mode. Backslashes are only escaped when
// they form a chain directly preceding ${{; all other backslashes are
// left unchanged.
func EscapeTemplate(s string) string {
	if !strings.Contains(s, "${{") {
		return s
	}

	var sb strings.Builder
	sb.Grow(len(s))
	for {
		i := strings.Index(s, "${{")
		if i < 0 {
			return sb.String() + s
		}

		// count backslashes preceding "${{"
		j := i
		for j > 0 && s[j-1] == '\\' {
			j--
		}

		sb.WriteString(s[:j])
		sb.WriteString(strings.Repeat("\\", (i-j)*2+1))
		sb.WriteString("${{")

		s = s[i+3:] // advance "${{"
	}
}

// parseTemplateLiteral unescapes template literal text. Backslashes are
// only significant when they form a chain directly preceding ${{; all
// other backslashes pass through unchanged.
func parseTemplateLiteral(str string) value.Value {
	var sb strings.Builder
	sb.Grow(len(str))
	for {
		i := strings.Index(str, "${{")
		if i < 0 {
			sb.WriteString(str)
			break
		}

		j := i
		for j > 0 && str[j-1] == '\\' {
			j--
		}
		// n is always odd; the lexer never emits an even n. See
		// TestParseTemplateLiteralBackslashDepth, where we test
		// the scenario anyway.
		n := i - j

		sb.WriteString(str[:j])
		sb.WriteString(strings.Repeat("\\", (n-1)/2))
		sb.WriteString("${{")

		str = str[i+3:]
	}
	return value.String(sb.String())
}

func WithInteroperabilityMode() Option {
	return func(parser *Parser) {
		parser.isInteropMode = true
	}
}
