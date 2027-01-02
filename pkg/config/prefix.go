package config

// Prefixed is implemented by config types that know their own koanf prefix.
// Register[T Prefixed] uses this to derive the prefix automatically, so
// callers never repeat the string.
type Prefixed interface {
	ConfigPrefix() string
}

// SourceLoader is an optional interface for config structs that also read keys
// outside their own prefix. Register calls LoadSource after the prefix has been
// unmarshaled and before Validate. A non-nil error aborts registration.
type SourceLoader interface {
	LoadSource(src Source) error
}
