package media

import (
	"errors"
	"log/slog"
)

// NewProviderWithFallback prefers exiftool. Only ErrExiftoolNotFound
// falls back to the native parser; other startup errors are returned as-is.
func NewProviderWithFallback(poolSize int) (provider Provider, native bool, err error) {
	provider, err = NewExiftoolProvider(poolSize)
	if err == nil {
		return provider, false, nil
	}

	if !errors.Is(err, ErrExiftoolNotFound) {
		return nil, false, err
	}

	slog.Warn(
		"Exiftool not found in PATH, falling back to native metadata parsing; " +
			"format coverage will be reduced (e.g. no HEIC support) and some dates " +
			"may be missed; install exiftool (e.g. `brew install exiftool`) for full coverage",
	)
	return NewNativeProvider(), true, nil
}
