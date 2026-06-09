package moa_test

import (
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gitlab.com/gitlab-org/moa"
	"gitlab.com/gitlab-org/moa/stdlib"
	"gitlab.com/gitlab-org/moa/value"
)

func TestGeneratedExpressions(t *testing.T) {
	const numTests = 100000
	inputs := make([]string, numTests)

	// Setup once
	env := stdlib.NewEnv()
	env.RegisterFunction(stdlib.Functions()...)
	env.RegisterFunction(stdlib.ExperimentalFunctions()...)

	for i := range numTests {
		if i%10000 == 0 {
			t.Logf("⚡ tested expressions: %d", i)
		}

		generator := newExpressionGenerator(int64(i))
		inputs[i] = generator.generate()

		// add new identifiers to env: ident.ident.ident = random word
		for ident := range generator.identifiers {
			env.AddContext(ident, value.MustMap(value.String(ident), value.MustMap(value.String(ident), value.String(generator.randomWord()))))
		}

		// don't use t.Run to make the test run faster
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("panic on expression %q: %v", inputs[i], r)
				}
			}()

			expr, err := moa.Parse(inputs[i])
			requireNoErr(t, err, inputs[i])

			_, err = moa.Evaluate(expr, env.Value())
			requireNoErr(t, err, inputs[i])
		}()
	}

	t.Logf("✔ tested all expressions: %d", numTests)
	save(t, inputs)
}

func save(t *testing.T, inputs []string) {
	t.Helper()

	if os.Getenv("MOA_GEN_TEST_SAVE_INPUTS") != "true" {
		t.Logf(`🚫set MOA_GEN_TEST_SAVE_INPUTS="true" to save generated inputs`)
		return
	}

	content := strings.Join(inputs, "\n") + "\n"
	err := os.WriteFile("expressions.txt", []byte(content), 0644)
	require.NoError(t, err)
	t.Logf("📄saved inputs to expressions.txt")
}

func requireNoErr(t *testing.T, err error, input string) {
	t.Helper()

	if errPos, ok := err.(moa.Position); ok {
		start := errPos.Offset()
		end := errPos.Offset() + errPos.Length()
		require.NoError(t, err, "failed to parse %q: full input: %s", input[start:end], input)
	}

	require.NoError(t, err, "failed to parse %s", input)
}

type expressionGenerator struct {
	rng          *rand.Rand
	depth        int
	numExprDepth int
	identifiers  map[string]struct{}
	functions    []string
	reserved     map[string]struct{}
}

func newExpressionGenerator(seed int64) *expressionGenerator {
	return &expressionGenerator{
		rng:         rand.New(rand.NewSource(seed)),
		identifiers: map[string]struct{}{},
		functions:   []string{"str", "num", "bool", "min"},
		reserved: map[string]struct{}{
			"array": {}, "as": {}, "break": {}, "case": {}, "const": {},
			"continue": {}, "default": {}, "else": {}, "fallthrough": {},
			"float": {}, "for": {}, "func": {}, "function": {}, "goto": {},
			"if": {}, "import": {}, "in": {}, "int": {}, "let": {}, "loop": {},
			"map": {}, "namespace": {}, "number": {}, "object": {}, "package": {},
			"range": {}, "return": {}, "string": {}, "struct": {}, "switch": {},
			"type": {}, "var": {}, "void": {}, "while": {},
		},
	}
}

func (g *expressionGenerator) generate() string {
	return g.expr()
}

func (g *expressionGenerator) expr() string {
	g.depth++
	defer func() { g.depth-- }()

	if g.depth >= 7 {
		return g.literal()
	}

	return g.equalChance(
		g.orExpr,
		g.andExpr,
		g.orExpr, // duplicate to increase frequency
		g.andExpr,
		g.selectExpr,
		func() string {
			return g.equalChance(
				g.literal,
				g.array,
				g.object,
				g.boolExpr,
				g.numberExpr,
				g.stringExpr,
				g.templateStringExpr,
			)
		},
	)
}

func (g *expressionGenerator) orExpr() string {
	return fmt.Sprintf("(%s||%s)", g.spaceify(g.expr()), g.spaceify(g.expr()))
}

func (g *expressionGenerator) andExpr() string {
	return fmt.Sprintf("(%s&&%s)", g.spaceify(g.expr()), g.spaceify(g.expr()))
}

func (g *expressionGenerator) boolExpr() string {
	boolExpr := g.equalChance(
		func() string { return g.spaceify("true") },
		func() string { return g.spaceify("false") },
		g.opExpr(g.expr, "==", g.expr),
		g.opExpr(g.expr, "!=", g.expr),
		g.opExpr(g.numberExpr, "<", g.numberExpr),
		g.opExpr(g.numberExpr, "<=", g.numberExpr),
		g.opExpr(g.numberExpr, ">", g.nonZeroNumber),
		g.opExpr(g.numberExpr, ">=", g.nonZeroNumber),
	)

	if g.decide(0.1) {
		return g.spaceify(fmt.Sprintf("!(%s)", boolExpr))
	}

	return boolExpr
}

func (g *expressionGenerator) stringExpr() string {
	return g.equalChance(
		g.stringLit,
		func() string {
			return g.spaceify(fmt.Sprintf("str(%s)", g.spaceify(g.expr())))
		},
	)
}

func (g *expressionGenerator) numberExpr() string {
	g.numExprDepth++
	defer func() { g.numExprDepth-- }()

	if g.numExprDepth >= 5 {
		return g.spaceify(g.number())
	}

	return g.equalChance(
		g.opExpr(g.numberExpr, "+", g.numberExpr),
		g.opExpr(g.numberExpr, "-", g.numberExpr),
		g.opExpr(g.numberExpr, "*", g.numberExpr),
		g.opExpr(g.numberExpr, "/", g.nonZeroNumber),
		g.opExpr(g.numberExpr, "%", g.nonZeroNumber),
		g.opExpr(g.numberExpr, "+", g.numberExpr),
		func() string {
			args := make([]string, g.rng.Intn(2)+1)

			for i := range len(args) {
				args[i] = g.numberExpr()
			}

			return g.spaceify(fmt.Sprintf("min(%s)", strings.Join(args, ",")))
		},
	)
}

func (g *expressionGenerator) templateStringExpr() string {
	var template strings.Builder

	for i := 0; i < 5; i++ {
		if g.decide(0.10) {
			break
		}

		template.WriteString(g.equalChance(
			func() string { return fmt.Sprintf("${{%s}}", g.spaceify(g.literal())) },
			func() string { return " " },
			func() string { return g.randomWord() },
		))
	}

	return g.spaceifyQuote(template.String())
}

func (g *expressionGenerator) selectExpr() string {
	selectExpr := g.equalChance(
		func() string {
			key := g.randomWord()
			return fmt.Sprintf(`{%s:%s}.%s`, g.spaceifyQuote(key), g.spaceify(g.expr()), key)
		},
		func() string {
			key := g.randomWord()
			return fmt.Sprintf(`{%s:%s}[%s]`, g.spaceifyQuote(key), g.spaceify(g.expr()), g.spaceifyQuote(key))
		},
		func() string {
			key := g.randomWord()
			return fmt.Sprintf(`{%s:%s}[%s]`, g.spaceify(key), g.spaceify(g.expr()), g.spaceifyQuote(key))
		},
		func() string {
			ident := g.identifier()
			return fmt.Sprintf(`{%s:%s}.%s`, g.spaceify(ident), g.spaceify(g.expr()), ident)
		},
		func() string {
			index := g.equalChance(func() string { return "0" }, func() string { return "1" })
			return fmt.Sprintf(`[%s,%s][%s]`, g.spaceify(g.expr()), g.spaceify(g.expr()), g.spaceify(index))
		},
		func() string { return g.identifier() },
		func() string {
			ident := g.identifier()
			return fmt.Sprintf("%s.%s", ident, ident)
		},
		func() string {
			ident := g.identifier()
			return fmt.Sprintf("%s.%s.%s", ident, ident, ident)
		},
		func() string {
			ident := g.identifier()
			return fmt.Sprintf(`%s.%s[%s]`, ident, ident, g.spaceifyQuote(ident))
		},
	)

	return g.spaceify(selectExpr)
}

func (g *expressionGenerator) opExpr(left func() string, op string, right func() string) func() string {
	return func() string {
		return g.spaceify(fmt.Sprintf("(%s%s%s)", left(), g.spaceify(op), right()))
	}
}

func (g *expressionGenerator) literal() string {
	return g.equalChance(
		func() string { return g.spaceify("null") },
		func() string { return g.spaceify("true") },
		func() string { return g.spaceify("false") },
		g.number,
		g.stringLit,
	)
}

func (g *expressionGenerator) number() string {
	sign := ""
	if g.decide(0.3) {
		sign = "-"
	} else if g.decide(0.1) {
		sign = "+"
	}

	return g.spaceify(fmt.Sprintf("%s%s", sign, g.nonZeroNumber()))
}

func (g *expressionGenerator) stringLit() string {
	strLit := g.equalChance(
		func() string { return fmt.Sprintf("'%s'", g.randomWord()) },
		func() string {
			return fmt.Sprintf("'%s${{%s}}%s'", g.spaceify(g.randomWord()), g.spaceify(g.numberExpr()), g.spaceify(g.randomWord()))
		},
		func() string {
			joinChar := " "
			if g.decide(0.2) {
				joinChar = g.equalChance(
					func() string { return "\\n" },
					func() string { return "\\t" },
					func() string { return "\\\"" },
				)
			}

			return fmt.Sprintf(`"%s%s%s"`, g.randomWord(), joinChar, g.randomWord())
		},
	)

	return g.spaceify(strLit)
}

func (g *expressionGenerator) identifier() string {
	ident := g.randomWord()

	g.identifiers[ident] = struct{}{}
	return ident
}

func (g *expressionGenerator) array() string {
	if g.decide(0.1) {
		return g.spaceify(fmt.Sprintf("[%s]", g.space()))
	}

	count := g.rng.Intn(3) + 1
	elements := make([]string, count)

	for i := 0; i < count; i++ {
		elements[i] = g.spaceify(g.expr())
	}

	return g.spaceify(fmt.Sprintf("[%s]", g.spaceify(strings.Join(elements, ", "))))
}

func (g *expressionGenerator) object() string {
	if g.decide(0.1) {
		return g.spaceify(fmt.Sprintf("{%s}", g.space()))
	}

	count := g.rng.Intn(3) + 1
	elements := make([]string, count)

	for i := range count {
		elements[i] = g.equalChance(
			func() string { return fmt.Sprintf(`%s:%s`, g.spaceifyQuote(g.randomWord()), g.spaceify(g.expr())) },
			func() string { return fmt.Sprintf(`%s:%s`, g.spaceify(g.randomWord()), g.spaceify(g.expr())) },
			func() string { return fmt.Sprintf(`(%s):%s`, g.spaceify(g.stringExpr()), g.spaceify(g.expr())) },
		)
	}

	return g.spaceify(fmt.Sprintf("{%s}", g.spaceify(strings.Join(elements, ", "))))
}

func (g *expressionGenerator) space() string {
	if g.decide(0.5) {
		return " "
	}
	return ""
}

func (g *expressionGenerator) spaceify(value string) string {
	return fmt.Sprintf("%s%s%s", g.space(), value, g.space())
}

func (g *expressionGenerator) spaceifyQuote(value string) string {
	return g.spaceify(fmt.Sprintf(`"%s"`, value))
}

func (g *expressionGenerator) randomWord() string {
	validFirstLetter := []rune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZαβγδϵ")
	validSecondLetter := append(validFirstLetter, []rune("0123456789_")...)

	// attempt to generate non-reserved word
	for attempt := 0; attempt < 3; attempt++ {
		wordLength := g.rng.Intn(3) + 7 // 7 - 10

		var word strings.Builder
		word.WriteRune(validFirstLetter[g.rng.Intn(len(validFirstLetter))])

		for i := 1; i < wordLength; i++ {
			word.WriteRune(validSecondLetter[g.rng.Intn(len(validSecondLetter))])
		}

		result := word.String()

		_, isRes := g.reserved[result]
		_, isIdent := g.identifiers[result]

		if !isRes && !isIdent {
			return result
		}
	}

	// Fallback if we can't generate a non-reserved word
	return "var" + fmt.Sprintf("%d", g.rng.Intn(1000))
}

func (g *expressionGenerator) nonZeroNumber() string {
	return g.equalChance(
		func() string {
			// Scientific notation (e.g., 1.23e4, 2.5e-3)
			base := g.rng.Intn(999) + 1 // 1-999
			decimal := g.rng.Intn(999)  // 0-998

			// Exponent can be positive or negative
			exponent := g.rng.Intn(10) // 0-9
			if g.decide(0.5) {
				exponent = -exponent
			}

			return fmt.Sprintf("%d.%de%d", base, decimal, exponent)
		},
		func() string {
			// Float (e.g., 123.456, 78.9)
			integer := g.rng.Intn(1000) + 1
			decimal := g.rng.Intn(1000)
			return fmt.Sprintf("%d.%d", integer, decimal)
		},
		func() string {
			// Integer (e.g., 42, 123)
			return fmt.Sprintf("%d", g.rng.Intn(10000)+1)
		},
	)
}

func (g *expressionGenerator) decide(probability float32) bool {
	return g.rng.Float32() < probability
}

func (g *expressionGenerator) equalChance(funcs ...func() string) string {
	if len(funcs) == 0 {
		return g.literal()
	}

	step := 1.0 / float32(len(funcs))
	val := g.rng.Float32()

	for i, fn := range funcs {
		if val < step*float32(i+1) {
			return fn()
		}
	}

	return funcs[len(funcs)-1]()
}
