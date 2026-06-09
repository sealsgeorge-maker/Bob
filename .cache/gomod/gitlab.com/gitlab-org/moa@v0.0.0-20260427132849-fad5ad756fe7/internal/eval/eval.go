package eval

import (
	"fmt"
	"strings"

	"gitlab.com/gitlab-org/moa/ast"
	"gitlab.com/gitlab-org/moa/value"
)

type state struct {
	env value.Value
}

// Error wraps evaluation errors with position information
type Error struct {
	Expr ast.Expr
	Err  error
}

func (e Error) Offset() int64 {
	return e.Expr.Offset()
}

func (e Error) Length() int64 {
	return e.Expr.Length()
}

func (e Error) Unwrap() error {
	return e.Err
}

func (e Error) Error() string {
	return fmt.Sprintf("runtime: %v at %d:%d", e.Err, e.Expr.Offset(), e.Expr.Length())
}

// eval evaluates an AST expression with the given data context
func Eval(expr ast.Expr, env value.Value) (value.Value, error) {
	state := &state{
		env: env,
	}

	result, err := eval(expr, state, false)
	if err != nil {
		return value.Null(), err
	}

	return result, nil
}

func eval(expr ast.Expr, state *state, canFunc bool) (value.Value, error) {
	switch e := expr.(type) {
	case *ast.Literal:
		return e.Value, nil

	case *ast.Ident:
		result, err := state.env.Attr(e.Name)
		if err != nil {
			return value.Null(), &Error{Expr: expr, Err: fmt.Errorf("identifier: %w", err)}
		}

		if !canFunc && result.Kind() == value.FuncKind {
			return value.Null(), &Error{expr, fmt.Errorf("cannot use function as value")}
		}

		return result, nil

	case *ast.Parentheses:
		return eval(e.Expr, state, canFunc)

	case *ast.Array:
		return array(e, state)

	case *ast.Object:
		return object(e, state)

	case *ast.Template:
		return template(e, state)

	case *ast.Selector:
		return selector(e, state)

	case *ast.Index:
		return index(e, state)

	case *ast.Unary:
		return unary(e, state)

	case *ast.Binary:
		return binary(e, state)

	case *ast.Call:
		return call(e, state)

	default:
		return value.Null(), fmt.Errorf("unknown expression type: %T", expr)
	}
}

func array(expr *ast.Array, state *state) (value.Value, error) {
	items := make([]value.Value, 0, len(expr.Items))

	for _, itemExpr := range expr.Items {
		item, err := eval(itemExpr, state, false)
		if err != nil {
			return value.Null(), err
		}

		items = append(items, item)
	}

	return value.NewList(items...), nil
}

func object(expr *ast.Object, state *state) (value.Value, error) {
	items := make([]value.Value, 0, len(expr.Items)*2)

	for _, kv := range expr.Items {
		key, err := eval(kv.Key, state, false)
		if err != nil {
			return value.Null(), err
		}

		if key.Kind() != value.StringKind {
			return value.Null(), &Error{Expr: kv.Key, Err: fmt.Errorf("must evaluate to string")}
		}

		val, err := eval(kv.Value, state, false)
		if err != nil {
			return value.Null(), err
		}

		items = append(items, key, val)
	}

	obj, err := value.NewMap(items...)
	if err != nil {
		return value.Null(), err
	}

	return obj, nil
}

func template(expr *ast.Template, state *state) (value.Value, error) {
	var sb strings.Builder
	var marks uint16
	for _, item := range expr.Exprs {
		result, err := eval(item, state, false)
		if err != nil {
			return value.Null(), err
		}

		sb.WriteString(result.String())
		marks |= result.Marks(false)
	}

	return value.String(sb.String()).WithMarks(marks), nil
}

func selector(expr *ast.Selector, state *state) (value.Value, error) {
	from, err := eval(expr.From, state, false)
	if err != nil {
		return value.Null(), err
	}

	selVal, err := eval(expr.Select, state, false)
	if err != nil {
		return value.Null(), err
	}

	result, err := from.Get(selVal)
	if err != nil {
		return value.Null(), &Error{Expr: expr, Err: err}
	}

	return result, nil
}

func index(expr *ast.Index, state *state) (value.Value, error) {
	from, err := eval(expr.From, state, false)
	if err != nil {
		return value.Null(), err
	}

	selVal, err := eval(expr.Index, state, false)
	if err != nil {
		return value.Null(), err
	}

	result, err := from.Get(selVal)
	if err != nil {
		return value.Null(), &Error{Expr: expr, Err: err}
	}

	return result, nil
}

func unary(expr *ast.Unary, state *state) (value.Value, error) {
	rhs, err := eval(expr.RHS, state, false)
	if err != nil {
		return value.Null(), err
	}

	result, err := UnaryOp(expr.Op, rhs)
	if err != nil {
		return value.Null(), &Error{Expr: expr, Err: err}
	}

	return result, nil
}

func binary(expr *ast.Binary, state *state) (value.Value, error) {
	lhs, err := eval(expr.LHS, state, false)
	if err != nil {
		return value.Null(), err
	}

	// handle or/and behaviour: we return either lhs or rhs, but we don't always need to evaluate rhs upfront
	switch {
	case expr.Op == ast.Or:
		if lhs.Truthy() {
			return lhs, nil
		}
		return eval(expr.RHS, state, false)

	// lhs && rhs always returns lhs if lhs false
	case expr.Op == ast.And:
		if !lhs.Truthy() {
			return lhs, nil
		}
		return eval(expr.RHS, state, false)
	}

	rhs, err := eval(expr.RHS, state, false)
	if err != nil {
		return value.Null(), err
	}

	result, err := BinaryOp(lhs, expr.Op, rhs)
	if err != nil {
		return value.Null(), &Error{Expr: expr, Err: err}
	}
	return result, nil
}

func call(expr *ast.Call, state *state) (value.Value, error) {
	val, err := eval(expr.From, state, true)
	if err != nil {
		return value.Null(), err
	}

	args := make([]value.Value, 0, len(expr.Arguments))
	for _, argExpr := range expr.Arguments {
		val, err := eval(argExpr, state, false)
		if err != nil {
			return value.Null(), err
		}

		args = append(args, val)
	}

	result, err := val.Call(args...)
	if err != nil {
		return value.Null(), &Error{Expr: expr, Err: err}
	}

	return result, nil
}

func UnaryOp(op ast.Op, rhs value.Value) (value.Value, error) {
	switch op {
	case ast.Add:
		if rhs.Kind() != value.NumberKind {
			return value.Null(), fmt.Errorf("%w: unary + only supported on numbers", value.ErrInvalidKind)
		}
		return rhs, nil

	case ast.Subtract:
		if rhs.Kind() != value.NumberKind {
			return value.Null(), fmt.Errorf("%w: unary - only supported on numbers", value.ErrInvalidKind)
		}

		return rhs.Negate()

	case ast.Not:
		return rhs.Not(), nil

	default:
		return value.Null(), fmt.Errorf("unsupported unary operator: %v", op)
	}
}

// BinaryOp evaluates a binary operation on two already-evaluated values.
// Note: Or/And are handled here for external callers; the internal binary()
// function short-circuits these before reaching BinaryOp.
func BinaryOp(lhs value.Value, op ast.Op, rhs value.Value) (value.Value, error) {
	switch op {
	case ast.Or:
		if lhs.Truthy() {
			return lhs, nil
		}
		return rhs, nil
	case ast.And:
		if lhs.Truthy() {
			return rhs, nil
		}
		return lhs, nil

	case ast.Equal:
		return lhs.Equal(rhs), nil
	case ast.NotEqual:
		return lhs.Equal(rhs).Not(), nil

	case ast.LessThan:
		return lhs.LessThan(rhs)
	case ast.LessThanEqual:
		return lhs.LessThanEqual(rhs)

	case ast.GreaterThan:
		return lhs.GreaterThan(rhs)
	case ast.GreaterThanEqual:
		return lhs.GreaterThanEqual(rhs)

	case ast.Add:
		return lhs.Add(rhs)
	case ast.Subtract:
		return lhs.Subtract(rhs)

	case ast.Multiply:
		return lhs.Multiply(rhs)
	case ast.Divide:
		return lhs.Divide(rhs)
	case ast.Modulo:
		return lhs.Modulo(rhs)

	default:
		return value.Null(), fmt.Errorf("unsupported binary operator: %v", op)
	}
}
