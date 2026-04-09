/*
Package fields is intended to be the SSOT for Go applications for all
of the field names used within our observability setup.

This is intended to help enforce consistency across components when it
comes to field names.

Labkit-Ruby:
https://gitlab.com/gitlab-org/ruby/gems/labkit-ruby/-/blob/master/lib/labkit/fields.rb?ref_type=heads

For Engineers Looking to add fields:

Please see the handbook page for more information
https://handbook.gitlab.com/handbook/engineering/architecture/design-documents/observability_field_standardisation/

Note: this Go package sets the standards for all Labkit variants. Other
Labkit variants will be derived from the fields defined within this package
to ensure consistency.
*/
package fields
