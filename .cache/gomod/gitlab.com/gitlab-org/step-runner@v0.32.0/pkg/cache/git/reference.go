package git

import (
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Reference is a reference to either a commit/branch/partial/tag, or an annotated tag
type Reference struct {
	ref          *plumbing.Reference
	annotatedTag *object.Tag
}

func NewReference(ref *plumbing.Reference) *Reference {
	return &Reference{ref: ref, annotatedTag: nil}
}

func NewReferenceToAnnotatedTag(tag *object.Tag) *Reference {
	return &Reference{ref: nil, annotatedTag: tag}
}
