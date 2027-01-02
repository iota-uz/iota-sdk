// Package oidc provides this package.
package oidc

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

const (
	rsaKeySize = 2048
	aesKeySize = 32 // AES-256

	// SQL queries for key management
	checkActiveKeysQuery  = `SELECT COUNT(*) FROM oidc.signing_keys WHERE is_active = true`
	insertSigningKeyQuery = `
		INSERT INTO oidc.signing_keys (key_id, algorithm, private_key, public_key, is_active)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (key_id) DO NOTHING`
	getActiveSigningKeyQuery = `SELECT key_id, private_key FROM oidc.signing_keys
		WHERE is_active = true
		ORDER BY created_at DESC
		LIMIT 1`
	getPublicKeysQuery = `SELECT public_key FROM oidc.signing_keys
		WHERE is_active = true
		ORDER BY created_at DESC`
	getPublicKeysWithIDQuery = `SELECT key_id, public_key FROM oidc.signing_keys
		WHERE is_active = true
		ORDER BY created_at DESC`
)

// BootstrapKeys generates RS256 keypair if oidc.signing_keys is empty.
// An advisory lock keeps processes that start together from each storing a key; it
// belongs to the transaction, so it cannot stay behind on a pooled connection.
// A process that finds a key does not wait for the lock. The one that gets it
// counts again and must see the key of the process before it, hence READ COMMITTED.
func BootstrapKeys(ctx context.Context, db *pgxpool.Pool, cryptoKey string) error {
	const op serrors.Op = "oidc.BootstrapKeys"

	// Lock ID 1 is reserved for OIDC key bootstrap
	const advisoryLockID = 1
	var count int
	if err := db.QueryRow(ctx, checkActiveKeysQuery).Scan(&count); err != nil {
		return serrors.Wrap(op, err)
	}
	if count > 0 {
		return nil
	}
	err := pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", advisoryLockID); err != nil {
			return fmt.Errorf("failed to acquire advisory lock: %w", err)
		}
		if err := tx.QueryRow(ctx, checkActiveKeysQuery).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return nil
		}
		return storeNewSigningKey(ctx, tx, cryptoKey)
	})
	if err != nil {
		return serrors.Wrap(op, err)
	}
	return nil
}

func storeNewSigningKey(ctx context.Context, tx pgx.Tx, cryptoKey string) error {
	// Generate new RSA keypair
	privateKey, err := rsa.GenerateKey(rand.Reader, rsaKeySize)
	if err != nil {
		return fmt.Errorf("failed to generate RSA key: %w", err)
	}

	// Marshal private key to PKCS8 format
	privateKeyBytes, err := x509.MarshalPKCS8PrivateKey(privateKey)
	if err != nil {
		return fmt.Errorf("failed to marshal private key: %w", err)
	}

	// PEM encode private key
	privateKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: privateKeyBytes,
	})

	// Encrypt private key with AES-256
	encryptedPrivateKey, err := encryptAES256(privateKeyPEM, cryptoKey)
	if err != nil {
		return fmt.Errorf("failed to encrypt private key: %w", err)
	}

	// Marshal public key to PKIX format
	publicKeyBytes, err := x509.MarshalPKIXPublicKey(&privateKey.PublicKey)
	if err != nil {
		return fmt.Errorf("failed to marshal public key: %w", err)
	}

	// PEM encode public key
	publicKeyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "PUBLIC KEY",
		Bytes: publicKeyBytes,
	})

	// Generate unique key ID
	keyID := uuid.New().String()

	// Store in database
	_, err = tx.Exec(
		ctx,
		insertSigningKeyQuery,
		keyID,
		"RS256",
		encryptedPrivateKey,
		publicKeyPEM,
		true,
	)
	if err != nil {
		return fmt.Errorf("failed to store signing key: %w", err)
	}

	return nil
}

// GetActiveSigningKey returns the active signing key (decrypted) and its key ID
func GetActiveSigningKey(ctx context.Context, db *pgxpool.Pool, cryptoKey string) (*rsa.PrivateKey, string, error) {
	const op serrors.Op = "oidc.GetActiveSigningKey"

	var keyID string
	var encryptedPrivateKey []byte

	err := db.QueryRow(ctx, getActiveSigningKeyQuery).Scan(&keyID, &encryptedPrivateKey)

	if err != nil {
		return nil, "", serrors.Wrap(op, fmt.Errorf("failed to query signing key: %w", err))
	}

	// Decrypt private key
	decryptedPEM, err := decryptAES256(encryptedPrivateKey, cryptoKey)
	if err != nil {
		return nil, "", serrors.Wrap(op, fmt.Errorf("failed to decrypt private key: %w", err))
	}

	// Decode PEM
	block, _ := pem.Decode(decryptedPEM)
	if block == nil {
		return nil, "", serrors.Wrap(op, fmt.Errorf("failed to decode PEM block"))
	}

	// Parse private key
	privateKey, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, "", serrors.Wrap(op, fmt.Errorf("failed to parse private key: %w", err))
	}

	rsaKey, ok := privateKey.(*rsa.PrivateKey)
	if !ok {
		return nil, "", serrors.Wrap(op, fmt.Errorf("private key is not RSA"))
	}

	return rsaKey, keyID, nil
}

// GetPublicKeys returns all active public keys for JWKS endpoint
func GetPublicKeys(ctx context.Context, db *pgxpool.Pool) ([]*rsa.PublicKey, error) {
	const op serrors.Op = "oidc.GetPublicKeys"

	rows, err := db.Query(ctx, getPublicKeysQuery)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	var publicKeys []*rsa.PublicKey
	for rows.Next() {
		var publicKeyPEM []byte
		if err := rows.Scan(&publicKeyPEM); err != nil {
			return nil, serrors.Wrap(op, err)
		}

		// Decode PEM
		block, _ := pem.Decode(publicKeyPEM)
		if block == nil {
			continue // Skip invalid PEM
		}

		// Parse public key
		publicKey, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			continue // Skip invalid key
		}

		rsaKey, ok := publicKey.(*rsa.PublicKey)
		if !ok {
			continue // Skip non-RSA keys
		}

		publicKeys = append(publicKeys, rsaKey)
	}

	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return publicKeys, nil
}

// PublicKeyWithID represents a public key with its database key_id
type PublicKeyWithID struct {
	KeyID     string
	PublicKey *rsa.PublicKey
}

// GetPublicKeysWithIDs retrieves all active public keys with their key IDs from the database
func GetPublicKeysWithIDs(ctx context.Context, db *pgxpool.Pool) ([]PublicKeyWithID, error) {
	const op serrors.Op = "oidc.GetPublicKeysWithIDs"

	rows, err := db.Query(ctx, getPublicKeysWithIDQuery)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	defer rows.Close()

	var keys []PublicKeyWithID
	for rows.Next() {
		var keyID string
		var publicKeyPEM []byte
		if err := rows.Scan(&keyID, &publicKeyPEM); err != nil {
			return nil, serrors.Wrap(op, err)
		}

		// Decode PEM
		block, _ := pem.Decode(publicKeyPEM)
		if block == nil {
			continue // Skip invalid PEM
		}

		// Parse public key
		publicKey, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			continue // Skip invalid key
		}

		rsaKey, ok := publicKey.(*rsa.PublicKey)
		if !ok {
			continue // Skip non-RSA keys
		}

		keys = append(keys, PublicKeyWithID{
			KeyID:     keyID,
			PublicKey: rsaKey,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return keys, nil
}

// Encryption helpers

// encryptAES256 encrypts data using AES-256-GCM
func encryptAES256(plaintext []byte, keyString string) ([]byte, error) {
	// Derive a 32-byte key from the provided string using SHA-256
	// SECURITY: Never truncate user input directly - use cryptographic hash
	hash := sha256.Sum256([]byte(keyString))
	key := hash[:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}

	// Prepend nonce to ciphertext
	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return ciphertext, nil
}

// decryptAES256 decrypts data using AES-256-GCM
func decryptAES256(ciphertext []byte, keyString string) ([]byte, error) {
	// Derive a 32-byte key from the provided string using SHA-256
	// SECURITY: Never truncate user input directly - use cryptographic hash
	hash := sha256.Sum256([]byte(keyString))
	key := hash[:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, fmt.Errorf("ciphertext too short")
	}

	// Extract nonce and ciphertext
	nonce, ciphertext := ciphertext[:nonceSize], ciphertext[nonceSize:]

	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}

	return plaintext, nil
}
