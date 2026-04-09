package ast

import (
	"gitlab.com/gitlab-org/moa/value"
)

// Expr represents a node in the AST.
type Expr interface {
	Offset() int64
	Length() int64
	Walk(Visitor) (Expr, error)
}

// Position stores token position information.
type Position struct {
	Off int64
	Len int64
}

// Offset returns the offset of the associated token.
func (p Position) Offset() int64 {
	return p.Off
}

// Length returns the length of the associated token.
func (p Position) Length() int64 {
	return p.Len
}

// Parentheses represents a parenthesized expression.
type Parentheses struct {
	Position
	Expr Expr
}

func (expr *Parentheses) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkItems(v, &expr.Expr)
	})
}

// Literal represents a literal value.
type Literal struct {
	Position
	value.Value
}

func (expr *Literal) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, nil)
}

// Ident represents an identifier reference.
type Ident struct {
	Position
	Name string
}

func (expr *Ident) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, nil)
}

// Template represents a string template.
type Template struct {
	Position
	Exprs []Expr
}

func (expr *Template) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkSlice(v, expr.Exprs)
	})
}

// Unary represents a unary operation.
type Unary struct {
	Position
	Op  Op
	RHS Expr
}

func (expr *Unary) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkItems(v, &expr.RHS)
	})
}

// Binary represents a binary operation.
type Binary struct {
	Position
	LHS Expr
	Op  Op
	RHS Expr
}

func (expr *Binary) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkItems(v, &expr.LHS, &expr.RHS)
	})
}

// Selector represents property access (obj.prop).
type Selector struct {
	Position
	From   Expr
	Select Expr
}

func (expr *Selector) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkItems(v, &expr.From, &expr.Select)
	})
}

// Index represents index access (arr[0]).
type Index struct {
	Position
	From  Expr
	Index Expr
}

func (expr *Index) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkItems(v, &expr.From, &expr.Index)
	})
}

// Array represents an array constructor [expr, expr, ...].
type Array struct {
	Position
	Items []Expr
}

func (expr *Array) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		return walkSlice(v, expr.Items)
	})
}

// Object represents an object constructor {expr: expr, ...}.
type Object struct {
	Position
	Items []ObjectItem
}

func (expr *Object) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		for i := range expr.Items {
			if err := walkItems(v, &expr.Items[i].Key, &expr.Items[i].Value); err != nil {
				return err
			}
		}

		return nil
	})
}

type ObjectItem struct {
	Key, Value Expr
}

// Call represents a function call.
type Call struct {
	Position
	From      Expr
	Arguments []Expr
}

func (expr *Call) Walk(v Visitor) (Expr, error) {
	return walk(expr, v, func(v Visitor) error {
		if err := walkItems(v, &expr.From); err != nil {
			return err
		}

		return walkSlice(v, expr.Arguments)
	})
}
