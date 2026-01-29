// Package autoscaler provides scheduling and capacity management for the Kubernetes executor.
//
// The cron parsing code is adapted from gitlab.com/gitlab-org/fleeting/taskscaler/internal/cron
// to allow for policy-based scheduling of idle capacity.
package autoscaler

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var (
	ErrAnyAlreadyGiven   = errors.New("* already given")
	ErrInvalidExpression = errors.New("invalid expression")
	ErrExceedsMinimum    = errors.New("exceeds minimum")
	ErrExceedsMaximum    = errors.New("exceeds maximum")
	ErrInvalidStepZero   = errors.New("step cannot be zero")
)

// Schedule represents a parsed cron schedule that can check if a time falls within it.
type Schedule interface {
	Contains(time.Time) bool
	String() string
}

type schedule struct {
	loc    *time.Location
	minute Expr
	hour   Expr
	dom    Expr
	month  Expr
	dow    Expr
}

func (s schedule) Contains(t time.Time) bool {
	t = t.In(s.loc)

	match := s.minute.match(Value(t.Minute())) &&
		s.hour.match(Value(t.Hour())) &&
		s.dom.match(Value(t.Day())) &&
		s.month.match(Value(t.Month()))

	if !match {
		return false
	}

	// handle sunday also being represented by a 7
	wd := t.Weekday()
	if wd == time.Sunday {
		return s.dow.match(Value(7)) || s.dow.match(Value(wd))
	}
	return s.dow.match(Value(wd))
}

func (s schedule) String() string {
	return s.minute.String() + " " +
		s.hour.String() + " " +
		s.dom.String() + " " +
		s.month.String() + " " +
		s.dow.String()
}

// ParseCron parses a cron expression with an optional timezone.
func ParseCron(input string, tz string) (Schedule, error) {
	loc := time.Local
	if tz != "" {
		var err error
		loc, err = time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("loading timezone: %w", err)
		}
	}

	var parser = [5]field{
		minuteExpr,
		hourExpr,
		domExpr,
		monthExpr,
		dowExpr,
	}

	f := strings.Fields(input)
	if len(f) != len(parser) {
		return nil, fmt.Errorf("invalid cron format")
	}

	var exprs [5]Expr
	for idx, input := range f {
		var err error
		exprs[idx], err = expression(parser[idx], input)
		if err != nil {
			return nil, err
		}
	}

	return schedule{
		loc:    loc,
		minute: exprs[0],
		hour:   exprs[1],
		dom:    exprs[2],
		month:  exprs[3],
		dow:    exprs[4],
	}, nil
}

type (
	// Expr is a cron expression component.
	Expr interface {
		match(Value) bool
		String() string
	}
	// Many represents multiple expressions (comma-separated).
	Many []Expr
	// Range represents a range expression (e.g., 1-5).
	Range struct {
		From Expr
		To   Expr
	}
	// Step represents a step expression (e.g., */5).
	Step struct {
		Range Expr
		Step  Value
		Max   Value
	}
	// All represents the wildcard (*).
	All struct{}
	// Value represents a single numeric value.
	Value uint8
)

type field struct {
	min   Value
	max   Value
	names map[string]Value
}

func (f field) Min() Value {
	return f.min
}

func (f field) Max() Value {
	return f.max
}

func (f field) Digit(input string) (Value, error) {
	var v Value

	input = strings.ToLower(input)

	v, ok := f.names[input]
	if !ok {
		i, err := strconv.ParseUint(input, 10, 8)
		if err != nil {
			return 0, fmt.Errorf("%w: %v", ErrInvalidExpression, input)
		} else {
			v = Value(i)
		}
	}

	if v < f.Min() {
		return v, fmt.Errorf("%w: %d", ErrExceedsMinimum, f.Min())
	}

	if v > f.Max() {
		return v, fmt.Errorf("%w: %d", ErrExceedsMaximum, f.Max())
	}

	return v, nil
}

var (
	minuteExpr = field{0, 59, nil}
	hourExpr   = field{0, 23, nil}
	domExpr    = field{1, 31, nil}
	monthExpr  = field{1, 12, map[string]Value{
		"jan": 1, "feb": 2, "mar": 3,
		"apr": 4, "may": 5, "jun": 6,
		"jul": 7, "aug": 8, "sep": 9,
		"oct": 10, "nov": 11, "dec": 12,
	}}
	dowExpr = field{0, 7, map[string]Value{
		"sun": 0, "mon": 1, "tue": 2,
		"wed": 3, "thu": 4, "fri": 5,
		"sat": 6,
	}}
)

func expression(f field, input string) (Expr, error) {
	var exprs Many
	var hasAny bool
	for _, co := range strings.Split(input, ",") {
		sl := strings.SplitN(co, "/", 2)
		if len(sl) == 2 {
			step, err := f.Digit(sl[1])
			if step == Value(0) {
				return exprs, ErrInvalidStepZero
			}
			if err != nil {
				return exprs, err
			}

			expr, err := unaryOrRangeExpression(f, sl[0])
			if err != nil {
				return exprs, err
			}

			exprs = append(exprs, Step{
				Range: expr,
				Step:  step,
			})
		} else {
			expr, err := unaryOrRangeExpression(f, co)
			if err != nil {
				return exprs, err
			}

			if _, ok := expr.(All); ok {
				if hasAny {
					return exprs, ErrAnyAlreadyGiven
				}
				hasAny = true
			}

			exprs = append(exprs, expr)
		}
	}

	return exprs, nil
}

func unaryOrRangeExpression(f field, input string) (Expr, error) {
	if input == "*" {
		return All{}, nil
	}

	da := strings.SplitN(input, "-", 2)
	if len(da) == 2 {
		from, err := f.Digit(da[0])
		if err != nil {
			return nil, err
		}

		to, err := f.Digit(da[1])
		if err != nil {
			return nil, err
		}

		return Range{
			From: from,
			To:   to,
		}, nil
	}

	return f.Digit(input)
}

func (e Many) match(v Value) bool {
	for _, expr := range e {
		if expr.match(v) {
			return true
		}
	}

	return false
}

func (e Many) String() string {
	var str []string
	for _, expr := range e {
		str = append(str, expr.String())
	}

	return strings.Join(str, ",")
}

func (e Range) match(v Value) bool {
	from := e.From.(Value)
	to := e.To.(Value)

	negate := from > to

	if v < from {
		return negate
	}
	if v > to {
		return negate
	}

	return !negate
}

func (e Range) String() string {
	return e.From.String() + "-" + e.To.String()
}

func (e Step) match(v Value) bool {
	return e.Range.match(v) && v%e.Step == 0
}

func (e Step) String() string {
	return e.Range.String() + "/" + strconv.FormatUint(uint64(e.Step), 10)
}

func (e All) match(_ Value) bool {
	return true
}

func (e All) String() string {
	return "*"
}

func (e Value) match(v Value) bool {
	return e == v
}

func (e Value) String() string {
	return strconv.FormatUint(uint64(e), 10)
}
