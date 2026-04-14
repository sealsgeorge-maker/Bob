package eval

import (
	"fmt"
	"testing"

	"gitlab.com/gitlab-org/moa/value"
)

func TestEval_Unicode(t *testing.T) {
	tests := []testCase{
		// Unicode in strings
		{"unicode in single quotes", "'hello 世界'", value.String("hello 世界"), ""},
		{"unicode in double quotes", "\"hello 世界\"", value.String("hello 世界"), ""},
		{"emoji in string", "'hello 👋 world 🌍'", value.String("hello 👋 world 🌍"), ""},
		{"mixed scripts", "'English العربية 中文 日本語'", value.String("English العربية 中文 日本語"), ""},
		{"accented characters", "'café naïve résumé'", value.String("café naïve résumé"), ""},
		{"cyrillic", "'Привет мир'", value.String("Привет мир"), ""},
		{"greek", "'Γειά σου κόσμε'", value.String("Γειά σου κόσμε"), ""},

		// Unicode in identifiers
		{"unicode identifier", "café", value.String("coffee"), ""},
		{"japanese identifier", "変数", value.Number(123), ""},
		{"arabic identifier", "متغير", value.String("variable"), ""},
		{"greek identifier", "μεταβλητή", value.Bool(true), ""},

		// Unicode in object keys
		{"unicode key", `{"名前": "Alice"}["名前"]`, value.String("Alice"), ""},
		{"emoji key", `{"🔑": "value"}["🔑"]`, value.String("value"), ""},
		{"accented key", `{"café": 42}.café`, value.Number(42), ""},

		// String operations with unicode
		{"concat unicode strings", "'hello' + ' 世界'", value.String("hello 世界"), ""},
		{"concat emoji", "'👋' + '🌍'", value.String("👋🌍"), ""},
		{"unicode equality", "'café' == 'café'", value.Bool(true), ""},
		{"different unicode not equal", "'café' == 'cafe'", value.Bool(false), ""},

		// Unicode in comparisons (lexicographic)
		{"unicode less than", "'abc' < 'café'", value.Bool(true), ""},
		{"emoji comparison", "'🌍' < '👋'", value.Bool(true), ""},
		{"unicode greater than", "'世界' > '中文'", value.Bool(false), ""},

		// Unicode in templates
		{"unicode in template", "\"hello ${{ name }}\"", value.String("hello 世界"), ""},
		{"emoji in template", "\"status: ${{ emoji }}\"", value.String("status: ✅"), ""},
		{"mixed scripts in template", "\"${{ greeting }} ${{ name }}\"", value.String("مرحبا 世界"), ""},

		// Unicode normalization
		{"composed vs decomposed different", "'\u00e9' == '\u0065\u0301'", value.Bool(false), ""}, // é (U+00E9) vs e + ́ (U+0065 U+0301)

		// Complex unicode scenarios
		{"nested object with unicode", `{"user": {"名前": "太郎"}}.user["名前"]`, value.String("太郎"), ""},
		{"array with unicode", "['English', '中文', 'العربية'][1]", value.String("中文"), ""},
		{"unicode in function arg", "identity('🎉')", value.String("🎉"), ""},

		// Edge cases
		{"zero-width characters", "'hello\u200Bworld'", value.String("hello\u200Bworld"), ""},
		{"rtl mark", "'hello\u200Fworld'", value.String("hello\u200Fworld"), ""},
		{"combining characters", "'e\u0301'", value.String("e\u0301"), ""}, // e with combining acute accent
	}

	env := value.MustMap(
		value.String("café"), value.String("coffee"),
		value.String("変数"), value.Number(123),
		value.String("متغير"), value.String("variable"),
		value.String("μεταβλητή"), value.Bool(true),
		value.String("name"), value.String("世界"),
		value.String("emoji"), value.String("✅"),
		value.String("greeting"), value.String("مرحبا"),
		value.String("identity"), value.Func(func(v ...value.Value) (value.Value, error) {
			if len(v) != 1 {
				return value.Null(), fmt.Errorf("expected 1 argument")
			}
			return v[0], nil
		}),
	)

	for _, tc := range tests {
		t.Run(tc.Name, tc.test(env))
	}
}
