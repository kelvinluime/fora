package common

import (
	"fmt"
	"strings"
	
	tea "github.com/charmbracelet/bubbletea"
	"github.com/kelvinluime/focora/styles"
)

// ErrorHandler provides common error handling functionality
type ErrorHandler interface {
	HandleError(error) tea.Cmd
	GetError() error
	ClearError()
	RenderError() string
}

// BaseErrorHandler implements common error handling
type BaseErrorHandler struct {
	err error
}

// NewErrorHandler creates a new error handler
func NewErrorHandler() *BaseErrorHandler {
	return &BaseErrorHandler{}
}

// HandleError sets the error and returns a command
func (eh *BaseErrorHandler) HandleError(err error) tea.Cmd {
	eh.err = err
	return nil // Could return a command to show notification, etc.
}

// GetError returns the current error
func (eh *BaseErrorHandler) GetError() error {
	return eh.err
}

// ClearError clears the current error
func (eh *BaseErrorHandler) ClearError() {
	eh.err = nil
}

// RenderError renders the error for display
func (eh *BaseErrorHandler) RenderError() string {
	if eh.err == nil {
		return ""
	}
	return styles.ErrorStatusMessageStyle(eh.err.Error())
}

// ErrorMessage represents different types of error messages
type ErrorMessage struct {
	Type    ErrorType
	Message string
	Details string
}

type ErrorType int

const (
	ErrorTypeValidation ErrorType = iota
	ErrorTypeNetwork
	ErrorTypeConfig
	ErrorTypeSystem
)

// ValidationError creates a validation error message
func ValidationError(message string, details ...string) ErrorMessage {
	return ErrorMessage{
		Type:    ErrorTypeValidation,
		Message: message,
		Details: strings.Join(details, "; "),
	}
}

// NetworkError creates a network error message
func NetworkError(message string, details ...string) ErrorMessage {
	return ErrorMessage{
		Type:    ErrorTypeNetwork,
		Message: message,
		Details: strings.Join(details, "; "),
	}
}

// ConfigError creates a configuration error message
func ConfigError(message string, details ...string) ErrorMessage {
	return ErrorMessage{
		Type:    ErrorTypeConfig,
		Message: message,
		Details: strings.Join(details, "; "),
	}
}

// SystemError creates a system error message
func SystemError(message string, details ...string) ErrorMessage {
	return ErrorMessage{
		Type:    ErrorTypeSystem,
		Message: message,
		Details: strings.Join(details, "; "),
	}
}

// Error implements the error interface
func (em ErrorMessage) Error() string {
	if em.Details != "" {
		return fmt.Sprintf("%s: %s", em.Message, em.Details)
	}
	return em.Message
}

// Render renders the error message with appropriate styling
func (em ErrorMessage) Render() string {
	var prefix string
	switch em.Type {
	case ErrorTypeValidation:
		prefix = "Validation Error"
	case ErrorTypeNetwork:
		prefix = "Network Error"
	case ErrorTypeConfig:
		prefix = "Configuration Error"
	case ErrorTypeSystem:
		prefix = "System Error"
	}
	
	message := fmt.Sprintf("%s: %s", prefix, em.Message)
	if em.Details != "" {
		message += fmt.Sprintf("\nDetails: %s", em.Details)
	}
	
	return styles.ErrorStatusMessageStyle(message)
}

// RetryableError represents an error that can be retried
type RetryableError struct {
	Err        error
	RetryCount int
	MaxRetries int
}

// NewRetryableError creates a new retryable error
func NewRetryableError(err error, maxRetries int) *RetryableError {
	return &RetryableError{
		Err:        err,
		RetryCount: 0,
		MaxRetries: maxRetries,
	}
}

// Error implements the error interface
func (re *RetryableError) Error() string {
	return fmt.Sprintf("%s (retry %d/%d)", re.Err.Error(), re.RetryCount, re.MaxRetries)
}

// CanRetry returns true if the error can be retried
func (re *RetryableError) CanRetry() bool {
	return re.RetryCount < re.MaxRetries
}

// Retry increments the retry count
func (re *RetryableError) Retry() {
	re.RetryCount++
}