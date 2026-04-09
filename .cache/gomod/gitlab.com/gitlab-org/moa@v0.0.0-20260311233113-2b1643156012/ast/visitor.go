package ast

// Visitor processes AST nodes with pre-order and post-order hooks.
type Visitor interface {
	// Enter is called before visiting children.
	// Return nil to skip visiting this node's children.
	// Return a visitor (typically self) to continue traversal.
	Enter(Expr) (Visitor, error)

	// Exit is called after visiting children.
	// Return the (possibly transformed) node.
	Exit(Expr) (Expr, error)
}

func walk(expr Expr, v Visitor, visit func(Visitor) error) (Expr, error) {
	childVisitor, err := v.Enter(expr)
	if err != nil {
		return nil, err
	}
	if childVisitor == nil {
		return expr, nil
	}

	if visit != nil {
		if err := visit(childVisitor); err != nil {
			return nil, err
		}
	}

	return v.Exit(expr)
}

// walkItems visits expressions and can edit them in place.
func walkItems(v Visitor, items ...*Expr) error {
	for _, item := range items {
		n, err := (*item).Walk(v)
		if err != nil {
			return err
		}
		*item = n
	}
	return nil
}

// walkSlice visits a slice of expressions and can edit them in place.
func walkSlice(v Visitor, items []Expr) error {
	for i, item := range items {
		var err error
		items[i], err = item.Walk(v)
		if err != nil {
			return err
		}
	}
	return nil
}
