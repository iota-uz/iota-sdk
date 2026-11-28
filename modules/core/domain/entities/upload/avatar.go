package upload

import (
	"errors"

	"github.com/gabriel-vasile/mimetype"
)

// AvatarAccept is ProfileRasterImage.Accept(), the accept value of avatar pickers.
var AvatarAccept = ProfileRasterImage.Accept()

// ErrAvatarType matches every ProfileRasterImage *RejectionError with errors.Is.
var ErrAvatarType = errors.New("unsupported profile image type")

// ValidateAvatarType applies the ProfileRasterImage rules to a name and the
// type detected from the content.
//
// Deprecated: set CreateDTO.Profile to ProfileRasterImage instead.
func ValidateAvatarType(name string, detected *mimetype.MIME) error {
	if detected == nil {
		return ErrAvatarType
	}
	if err := DefaultPolicy().check(ProfileRasterImage, name, detected, nil, false); err != nil {
		return ErrAvatarType
	}
	return nil
}
