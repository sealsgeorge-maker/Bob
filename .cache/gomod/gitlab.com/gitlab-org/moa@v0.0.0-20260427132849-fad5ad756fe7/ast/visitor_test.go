package ast

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa/value"
)

// countingVisitor counts how many times each node type is visited
type countingVisitor struct {
	count map[string]int
}

func (v *countingVisitor) Enter(expr Expr) (Visitor, error) {
	return v, nil // Continue to all children
}

func (v *countingVisitor) Exit(expr Expr) (Expr, error) {
	if v.count == nil {
		v.count = make(map[string]int)
	}
	v.count[fmt.Sprintf("%T", expr)]++
	return expr, nil
}

func TestVisitor(t *testing.T) {
	var visitor countingVisitor

	// Build a complex expression tree
	in := &Binary{
		LHS: &Call{
			From: &Literal{Value: value.Func(nil)},
			Arguments: []Expr{
				&Parentheses{
					Expr: &Binary{
						LHS: &Literal{Value: value.Number(123)},
						Op:  Subtract,
						RHS: &Template{Exprs: []Expr{&Literal{Value: value.Number(100)}}},
					},
				},
			},
		},
		Op: Add,
		RHS: &Call{
			From: &Literal{Value: value.Func(nil)},
			Arguments: []Expr{
				&Unary{
					Op: Add,
					RHS: &Index{
						From: &Array{
							Items: []Expr{
								&Selector{
									From: &Object{
										Items: []ObjectItem{
											{
												Key:   &Literal{Value: value.String("foo")},
												Value: &Literal{Value: value.String("bar")},
											},
										},
									},
									Select: &Ident{Name: "foo"},
								},
							},
						},
						Index: &Literal{Value: value.Number(1)},
					},
				},
			},
		},
	}

	expected := map[string]int{
		"*ast.Literal":     7,
		"*ast.Call":        2,
		"*ast.Binary":      2,
		"*ast.Template":    1,
		"*ast.Ident":       1,
		"*ast.Parentheses": 1,
		"*ast.Selector":    1,
		"*ast.Index":       1,
		"*ast.Array":       1,
		"*ast.Object":      1,
		"*ast.Unary":       1,
	}

	_, err := in.Walk(&visitor)
	require.NoError(t, err)
	require.Equal(t, expected, visitor.count)
}

// modifyingVisitor transforms Add operations to Subtract
type modifyingVisitor struct {
	changed bool
}

func (v *modifyingVisitor) Enter(expr Expr) (Visitor, error) {
	return v, nil // Continue to all children
}

func (v *modifyingVisitor) Exit(expr Expr) (Expr, error) {
	switch e := expr.(type) {
	case *Binary:
		if e.Op == Add {
			v.changed = true
			return &Binary{
				Position: e.Position,
				LHS:      e.LHS,
				Op:       Subtract,
				RHS:      e.RHS,
			}, nil
		}

		if e.Op == Divide {
			return expr, assert.AnError
		}
	}

	return expr, nil
}

func TestModifyingVisitor(t *testing.T) {
	tests := []struct {
		name string
		in   Expr
		out  Expr
		err  bool
	}{
		{
			name: "no change",
			in:   &Parentheses{Expr: &Binary{LHS: &Literal{Value: value.Number(123)}, Op: Subtract, RHS: &Literal{Value: value.Number(100)}}},
			out:  &Parentheses{Expr: &Binary{LHS: &Literal{Value: value.Number(123)}, Op: Subtract, RHS: &Literal{Value: value.Number(100)}}},
		},
		{
			name: "change",
			in:   &Binary{LHS: &Parentheses{Expr: &Literal{Value: value.Number(123)}}, Op: Add, RHS: &Literal{Value: value.Number(100)}},
			out:  &Binary{LHS: &Parentheses{Expr: &Literal{Value: value.Number(123)}}, Op: Subtract, RHS: &Literal{Value: value.Number(100)}},
		},
		{
			name: "error on divide",
			in:   &Binary{LHS: &Parentheses{Expr: &Literal{Value: value.Number(123)}}, Op: Divide, RHS: &Literal{Value: value.Number(100)}},
			out:  &Binary{LHS: &Parentheses{Expr: &Literal{Value: value.Number(123)}}, Op: Divide, RHS: &Literal{Value: value.Number(100)}},
			err:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var visitor modifyingVisitor

			expr, err := tc.in.Walk(&visitor)
			if !tc.err {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Equal(t, tc.out, expr)

			if !assert.ObjectsAreEqual(tc.in, tc.out) {
				require.True(t, visitor.changed)
			}
		})
	}
}

// skippingVisitor demonstrates subtree skipping
type skippingVisitor struct {
	visitedTypes map[string]int
	skippedCalls int
}

func (v *skippingVisitor) Enter(expr Expr) (Visitor, error) {
	if v.visitedTypes == nil {
		v.visitedTypes = make(map[string]int)
	}

	// Skip function calls entirely - don't visit arguments
	if _, ok := expr.(*Call); ok {
		v.skippedCalls++
		return nil, nil // Skip children!
	}

	return v, nil
}

func (v *skippingVisitor) Exit(expr Expr) (Expr, error) {
	// Count non-call types
	v.visitedTypes[fmt.Sprintf("%T", expr)]++
	return expr, nil
}

func TestSkippingVisitor(t *testing.T) {
	// Expression: func(1, 2) + 3
	expr := &Binary{
		LHS: &Call{
			From: &Literal{Value: value.Func(nil)},
			Arguments: []Expr{
				&Literal{Value: value.Number(1)},
				&Literal{Value: value.Number(2)},
			},
		},
		Op:  Add,
		RHS: &Literal{Value: value.Number(3)},
	}

	visitor := &skippingVisitor{}
	_, err := expr.Walk(visitor)
	require.NoError(t, err)

	// Should have skipped the Call node (no Exit called)
	require.Equal(t, 1, visitor.skippedCalls)

	// Should have visited Binary and one Literal (the RHS)
	// Should NOT have visited the Call's function or arguments
	assert.Equal(t, 1, visitor.visitedTypes["*ast.Binary"])
	assert.Equal(t, 1, visitor.visitedTypes["*ast.Literal"])
	assert.Equal(t, 0, visitor.visitedTypes["*ast.Call"]) // Skipped - no Exit
}

// depthTrackingVisitor tracks traversal depth
type depthTrackingVisitor struct {
	depth    int
	maxDepth int
}

func (v *depthTrackingVisitor) Enter(expr Expr) (Visitor, error) {
	v.depth++
	if v.depth > v.maxDepth {
		v.maxDepth = v.depth
	}
	return v, nil
}

func (v *depthTrackingVisitor) Exit(expr Expr) (Expr, error) {
	v.depth--
	return expr, nil
}

func TestDepthTracking(t *testing.T) {
	// Nested expression: (1 + (2 + 3))
	expr := &Binary{
		LHS: &Literal{Value: value.Number(1)},
		Op:  Add,
		RHS: &Binary{
			LHS: &Literal{Value: value.Number(2)},
			Op:  Add,
			RHS: &Literal{Value: value.Number(3)},
		},
	}

	visitor := &depthTrackingVisitor{}
	_, err := expr.Walk(visitor)
	require.NoError(t, err)

	// Should be back to depth 0
	require.Equal(t, 0, visitor.depth)

	// Max depth should be 3 (Binary -> Binary -> Literal)
	require.Equal(t, 3, visitor.maxDepth)
}
