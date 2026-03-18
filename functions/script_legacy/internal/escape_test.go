//go:build !integration

package internal

import "testing"

func TestEscapeForAnsiC(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "no escaping needed",
			input:    "hello world",
			expected: "hello world",
		},
		{
			name:     "backslash",
			input:    `path\to\file`,
			expected: "path\\\\\\\\to\\\\\\\\file",
		},
		{
			name:     "single quote",
			input:    "it's working",
			expected: "it\\'s working",
		},
		{
			name:     "newline",
			input:    "line1\nline2",
			expected: "line1\\nline2",
		},
		{
			name:     "tab",
			input:    "col1\tcol2",
			expected: "col1\\tcol2",
		},
		{
			name:     "carriage return",
			input:    "text\rmore",
			expected: "text\\rmore",
		},
		{
			name: "mixed special chars",
			input: `echo 'hello'
world\test`,
			expected: "echo \\'hello\\'\\nworld\\\\\\\\test",
		},
		{
			name:     "command with quotes",
			input:    `echo "hello" 'world'`,
			expected: "echo \\\"hello\\\" \\'world\\'",
		},
		{
			name:     "ANSI escape sequence - ESC character",
			input:    "\x1b[1;32mGreen\x1b[0m",
			expected: "\\x1b[1;32mGreen\\x1b[0m",
		},
		{
			name:     "terminal clear screen",
			input:    "\x1b[2J\x1b[H",
			expected: "\\x1b[2J\\x1b[H",
		},
		{
			name:     "null byte",
			input:    "text\x00more",
			expected: "text\\x00more",
		},
		{
			name:     "DEL character",
			input:    "text\x7fmore",
			expected: "text\\x7fmore",
		},
		{
			name:     "non-ASCII characters",
			input:    "café",
			expected: "caf\\xc3\\xa9",
		},
		{
			name:     "mixed control and printable",
			input:    "Hello\x1b[31mRed\x1b[0mWorld",
			expected: "Hello\\x1b[31mRed\\x1b[0mWorld",
		},
		{
			name:     "literal backslash-033 red foreground",
			input:    `\033[31m`,
			expected: "\\\\\\\\033[31m",
		},
		{
			name:     "literal backslash-033 reset",
			input:    `\033[0m`,
			expected: "\\\\\\\\033[0m",
		},
		{
			name:     "literal backslash-033 bold blue",
			input:    `\033[1;34m`,
			expected: "\\\\\\\\033[1;34m",
		},
		{
			name:     "literal backslash-033 green background",
			input:    `\033[42m`,
			expected: "\\\\\\\\033[42m",
		},
		{
			name:     "literal backslash-x1b hex escape",
			input:    `\x1bHello`,
			expected: "\\\\\\\\x1bHello",
		},
		{
			name:     "literal backslash-e bash escape",
			input:    `\eHello`,
			expected: "\\\\\\\\eHello",
		},
		{
			name:     "literal backslash-u unicode escape",
			input:    `\u001b`,
			expected: "\\\\\\\\u001b",
		},
		{
			name:     "literal backslash-X uppercase hex",
			input:    `\X1b`,
			expected: "\\\\\\\\X1b",
		},
		{
			name:     "literal backslash-E uppercase bash escape",
			input:    `\E`,
			expected: "\\\\\\\\E",
		},
		{
			name:     "consecutive backslashes four",
			input:    `\\\\`,
			expected: "\\\\\\\\\\\\\\\\",
		},
		{
			name:     "triple backslash",
			input:    `\\\`,
			expected: "\\\\\\\\\\\\",
		},
		{
			name:     "trailing backslash",
			input:    `test\`,
			expected: "test\\\\",
		},
		{
			name:     "backslash before non-printf char",
			input:    `\z`,
			expected: "\\\\z",
		},
		{
			name:     "backslash before uppercase non-printf char",
			input:    `\Z`,
			expected: "\\\\Z",
		},
		{
			name:     "multiple printf-sensitive sequences",
			input:    `\n\t\r\a`,
			expected: "\\\\\\\\n\\\\\\\\t\\\\\\\\r\\\\\\\\a",
		},
		{
			name:     "backslash before b and f and v",
			input:    `\b\f\v`,
			expected: "\\\\\\\\b\\\\\\\\f\\\\\\\\v",
		},
		{
			name:     "real ESC char with dollar sign",
			input:    "\x1b[31m$HOME\x1b[0m",
			expected: "\\x1b[31m\\$HOME\\x1b[0m",
		},
		{
			name:     "literal escape string with double quotes",
			input:    `echo "\033[31mred\033[0m"`,
			expected: "echo \\\"\\\\\\\\033[31mred\\\\\\\\033[0m\\\"",
		},
		{
			name:     "dollar and literal backslash-n",
			input:    `$VAR\ntext`,
			expected: "\\$VAR\\\\\\\\ntext",
		},
		{
			name:     "all shell metacharacters together",
			input:    `$"'\`,
			expected: "\\$\\\"\\'\\\\",
		},
		{
			name:     "complex command with literal ANSI",
			input:    `printf "\033[31m%s\033[0m\n" "$msg"`,
			expected: "printf \\\"\\\\\\\\033[31m%s\\\\\\\\033[0m\\\\\\\\n\\\" \\\"\\$msg\\\"",
		},
		{
			name:     "backtick is escaped for double-quoted context",
			input:    "echo `date`",
			expected: "echo \\`date\\`",
		},
		{
			name:     "backticks inside single quotes",
			input:    "echo '`whoami`'",
			expected: "echo \\'\\`whoami\\`\\'",
		},
		{
			name:     "real ESC bold and dim combined",
			input:    "\x1b[1m\x1b[2mtext\x1b[0m",
			expected: "\\x1b[1m\\x1b[2mtext\\x1b[0m",
		},
		{
			name:     "real ESC 256-color foreground",
			input:    "\x1b[38;5;196mred\x1b[0m",
			expected: "\\x1b[38;5;196mred\\x1b[0m",
		},
		{
			name:     "real ESC RGB truecolor",
			input:    "\x1b[38;2;255;0;0mred\x1b[0m",
			expected: "\\x1b[38;2;255;0;0mred\\x1b[0m",
		},
		{
			name:     "mixed real ESC and shell metacharacters",
			input:    "\x1b[31m$USER said \"hello\" at `date`\x1b[0m",
			expected: "\\x1b[31m\\$USER said \\\"hello\\\" at \\`date\\`\\x1b[0m",
		},
		{
			name:     "literal octal sequences with surrounding text",
			input:    `Status: \033[32mOK\033[0m - done`,
			expected: "Status: \\\\\\\\033[32mOK\\\\\\\\033[0m - done",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := EscapeForAnsiC(tt.input)
			if result != tt.expected {
				t.Errorf("EscapeForAnsiC(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestEscapeForAnsiC_SecurityFeatures(t *testing.T) {
	// Test that terminal manipulation sequences are properly escaped
	tests := []struct {
		name        string
		input       string
		description string
	}{
		{
			name:        "prevent screen clear",
			input:       "\x1b[2J",
			description: "ESC[2J clears entire screen",
		},
		{
			name:        "prevent cursor positioning",
			input:       "\x1b[10;20H",
			description: "ESC[10;20H positions cursor at row 10, col 20",
		},
		{
			name:        "prevent color manipulation",
			input:       "\x1b[31m\x1b[42m",
			description: "ESC[31m red foreground, ESC[42m green background",
		},
		{
			name:        "prevent line deletion",
			input:       "\x1b[2K",
			description: "ESC[2K deletes entire line",
		},
		{
			name:        "prevent scrolling region manipulation",
			input:       "\x1b[1;24r",
			description: "ESC[1;24r sets scrolling region",
		},
		{
			name:        "prevent title change via OSC",
			input:       "\x1b]0;pwned\x07",
			description: "ESC]0;...BEL sets terminal title",
		},
		{
			name:        "prevent 256-color abuse",
			input:       "\x1b[38;5;0m\x1b[48;5;0m",
			description: "Black text on black background hides content",
		},
		{
			name:        "prevent cursor save and restore",
			input:       "\x1b[s\x1b[10;1H\x1b[2Kfake log\x1b[u",
			description: "Save cursor, move, clear line, write, restore",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := EscapeForAnsiC(tt.input)
			// Verify that ESC character (0x1B) is hex-escaped
			if !containsHexEscape(result) {
				t.Errorf("Expected %s to be hex-escaped for security, got: %q", tt.description, result)
			}
		})
	}
}

func containsHexEscape(s string) bool {
	return len(s) >= 4 && s[0] == '\\' && s[1] == 'x'
}

func TestEscapeForPosix(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "empty string",
			input:    "",
			expected: "''",
		},
		{
			name:     "simple text",
			input:    "hello",
			expected: "hello",
		},
		{
			name:     "text with space",
			input:    "hello world",
			expected: `"hello world"`,
		},
		{
			name:     "double quote",
			input:    `echo "hello"`,
			expected: `"echo \"hello\""`,
		},
		{
			name:     "backtick",
			input:    "echo `date`",
			expected: "\"echo \\`date\\`\"",
		},
		{
			name:     "backslash",
			input:    `path\to\file`,
			expected: `"path\\to\\file"`,
		},
		{
			name:     "dollar sign",
			input:    "echo $VAR",
			expected: `"echo \$VAR"`,
		},
		{
			name:     "special chars needing quotes",
			input:    "test!value",
			expected: `"test!value"`,
		},
		{
			name:     "command with multiple special chars",
			input:    `echo "test" $VAR | grep foo`,
			expected: `"echo \"test\" \$VAR | grep foo"`,
		},
		{
			name:     "parentheses",
			input:    "cmd (arg1 arg2)",
			expected: `"cmd (arg1 arg2)"`,
		},
		{
			name:     "glob patterns",
			input:    "ls *.txt",
			expected: `"ls *.txt"`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := EscapeForPosix(tt.input)
			if result != tt.expected {
				t.Errorf("EscapeForPosix(%q) = %q, want %q", tt.input, result, tt.expected)
			}
		})
	}
}
