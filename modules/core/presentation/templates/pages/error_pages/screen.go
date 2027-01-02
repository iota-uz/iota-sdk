//nolint:staticcheck // ST1003 package name follows directory naming
package error_pages

import "github.com/a-h/templ"

type screenProps struct {
	Illustration templ.Component
	// TitleID is the id of the heading that names the screen.
	TitleID string
	Eyebrow string
	Title   string
	Reason  string
	Attrs   templ.Attributes
}
