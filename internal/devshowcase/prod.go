//go:build !dev

package devshowcase

import "github.com/iota-uz/iota-sdk/pkg/composition"

// Components are the development server's showcase components; a production build has none.
func Components() []composition.Component { return nil }
