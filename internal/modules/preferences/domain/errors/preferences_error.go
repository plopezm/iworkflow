// Package errors holds the business errors of the preferences module.
//
// The messages are the exact texts the settings screen has always shown; they are not translated
// through i18n because the Rust build never translated them either.
package errors

import (
	"errors"
	"fmt"
)

// ErrInvalidAccessToken reports a value that is not a well-formed access token.
var ErrInvalidAccessToken = errors.New("token de acceso no válido")

// ErrCorruptAppearance reports a stored look this build cannot read or validate. The repository returns it with no
// look, and the use case answers with the defaults; the caller can log it apart from a storage failure.
var ErrCorruptAppearance = errors.New("saved appearance is corrupt")

// ErrCorruptListenAddress reports a stored listen address this build cannot read. The repository returns it together
// with the every-interface default, so the caller can log the widening apart from a storage failure.
var ErrCorruptListenAddress = errors.New("saved listen address is corrupt")

// UnsupportedLanguageError reports a language code the interface is not translated into.
type UnsupportedLanguageError struct {
	Code string
}

func (e *UnsupportedLanguageError) Error() string {
	return "idioma no soportado: " + e.Code
}

// InvalidPortError reports a port outside the unprivileged range. Input that is not a number at
// all is reported with port 0.
type InvalidPortError struct {
	Port uint16
}

func (e *InvalidPortError) Error() string {
	return fmt.Sprintf("puerto no válido: %d (usa un puerto entre 1024 y 65535)", e.Port)
}

// RepositoryError wraps a storage failure.
type RepositoryError struct {
	Cause error
}

func (e *RepositoryError) Error() string {
	return "error de almacenamiento: " + fmt.Sprint(e.Cause)
}

// Unwrap exposes the storage failure to errors.Is and errors.As.
func (e *RepositoryError) Unwrap() error {
	return e.Cause
}

// ErrPickerUnavailable reports that this machine cannot open a native file dialog.
var ErrPickerUnavailable = errors.New("no se pudo abrir el selector de archivos del sistema")

// InvalidShellError reports a terminal shell path that cannot be a program path.
type InvalidShellError struct {
	Path string
}

func (e *InvalidShellError) Error() string {
	return fmt.Sprintf("shell no válido: %q (indica la ruta de un ejecutable en una sola línea)", e.Path)
}

// InvalidAgentModeError reports a default agent mode that is neither chat nor terminal.
type InvalidAgentModeError struct {
	Value string
}

func (e *InvalidAgentModeError) Error() string {
	return fmt.Sprintf("modo de agente no válido: %q (usa chat o terminal)", e.Value)
}

// InvalidThemeError reports a color scheme that is neither light, dark nor system.
type InvalidThemeError struct {
	Value string
}

func (e *InvalidThemeError) Error() string {
	return fmt.Sprintf("tema no válido: %q (usa light, dark o system)", e.Value)
}

// InvalidAddressError reports a listen address that is not an IPv4 address other devices could reach.
type InvalidAddressError struct {
	Address string
}

func (e *InvalidAddressError) Error() string {
	return fmt.Sprintf("dirección no válida: %q (usa 0.0.0.0 o la dirección IPv4 de una interfaz)", e.Address)
}
