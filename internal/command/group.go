package command

import "github.com/naja-go/naja"

// AddGroup registers related commands under a heading in the parent's help.
func AddGroup(parent *naja.Command, title string, children ...*naja.Command) {
	parent.AddGroup(&naja.Group{ID: title, Title: title + ":"})
	for _, child := range children {
		child.GroupID = title
	}
	parent.AddCommand(children...)
}
