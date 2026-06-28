#!/bin/bash

# This is a test script to verify the fix for issue #38776
# It simulates the behavior of the SourceEnv method in the BashWriter struct

# Create a temporary file with quoted variables
echo 'SOME_VAL="1"' > samplefile.env
echo 'ANOTHER_VAL="test with spaces"' >> samplefile.env
echo 'UNQUOTED_VAL=unquoted' >> samplefile.env

# Print the file content
echo "Content of samplefile.env:"
cat samplefile.env
echo ""

# Method 1: Direct source (original behavior, works correctly)
echo "Method 1 (source):"
source samplefile.env
echo "SOME_VAL=$SOME_VAL"
echo "ANOTHER_VAL=$ANOTHER_VAL"
echo "UNQUOTED_VAL=$UNQUOTED_VAL"
echo ""

# Reset variables
unset SOME_VAL ANOTHER_VAL UNQUOTED_VAL

# Method 2: The old way that caused the issue
echo "Method 2 (export each line directly):"
while read -r line; do export "$line"; done < samplefile.env
echo "SOME_VAL=$SOME_VAL"
echo "ANOTHER_VAL=$ANOTHER_VAL"
echo "UNQUOTED_VAL=$UNQUOTED_VAL"
echo ""

# Reset variables
unset SOME_VAL ANOTHER_VAL UNQUOTED_VAL

# Method 3: The fixed method with regex extraction and eval
echo "Method 3 (fixed with regex and eval):"
while IFS= read -r line; do
    if [[ "$line" =~ ^([^=]+)=(.*)$ ]]; then
        var_name="${BASH_REMATCH[1]}"
        var_value="${BASH_REMATCH[2]}"
        # This eval properly handles the quoted values
        eval "export $var_name=$var_value"
    fi
done < samplefile.env
echo "SOME_VAL=$SOME_VAL"
echo "ANOTHER_VAL=$ANOTHER_VAL"
echo "UNQUOTED_VAL=$UNQUOTED_VAL"
echo ""

# Clean up
rm samplefile.env

echo "Test completed. Method 3 should show correctly extracted values without quotes."