package upload

import (
	"crypto/sha256"
	"encoding/hex"
)

// ContentHash is the Hash of a new upload with this content: the lower-case
// hex SHA-256. Uploads stored by earlier releases keep the MD5 they were stored
// with, so look content up with UploadService.GetByContent, not by hash.
func ContentHash(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}
