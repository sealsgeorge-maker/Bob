#!/bin/bash

# Create a test file with a quoted value
echo 'SOME_VAL=\"1\"' > test_env_file

# Test the current implementation
echo "Buggy implementation:"
export_buggy_implementation() {
  while read -r line; do export "$line"; done < test_env_file
}
export_buggy_implementation
echo "Value after export_buggy_implementation: SOME_VAL=$SOME_VAL"

# Reset the variable
unset SOME_VAL

# Test the fixed implementation
echo -e "\nFixed implementation:"
export_fixed_implementation() {
  while IFS= read -r line; do
    if [[ "$line" =~ ^([^=]+)=(.*)$ ]]; then
      var_name="${BASH_REMATCH[1]}"
      var_value="${BASH_REMATCH[2]}"
      # This eval properly handles the quoted values
      eval "export $var_name=$var_value"
    fi
  done < test_env_file
}
export_fixed_implementation
echo "Value after export_fixed_implementation: SOME_VAL=$SOME_VAL"

# Reset the variable
unset SOME_VAL

# Test using source
echo -e "\nExpected behavior (using source):"
source test_env_file
echo "Value after source: SOME_VAL=$SOME_VAL"

# Compare outputs
echo -e "\nTest results:"
unset SOME_VAL
export_buggy_implementation
BUGGY_VAL="$SOME_VAL"

unset SOME_VAL
export_fixed_implementation
FIXED_VAL="$SOME_VAL"

unset SOME_VAL
source test_env_file
SOURCE_VAL="$SOME_VAL"

echo "Buggy implementation produces: $BUGGY_VAL"
echo "Fixed implementation produces: $FIXED_VAL"
echo "Source command produces: $SOURCE_VAL"
echo "Fixed matches source: $([[ "$FIXED_VAL" == "$SOURCE_VAL" ]] && echo 'Yes' || echo 'No')"
echo "Buggy matches source: $([[ "$BUGGY_VAL" == "$SOURCE_VAL" ]] && echo 'Yes' || echo 'No')"