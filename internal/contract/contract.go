// Package contract contains the DTOs and errors exchanged over the internal HTTP API.
package contract

import (
	"errors"
	"time"

	"hr-system/internal/domain"
)

const SessionLifetime = 8 * time.Hour
const EarliestHireDate = "1900-01-01"

type EmployeeInput struct {
	Name         string        `json:"name"`
	Number       string        `json:"number"`
	Hired        string        `json:"hired"`
	DepartmentID int64         `json:"department_id"`
	PositionID   int64         `json:"position_id"`
	Status       domain.Status `json:"status"`
}

type Credentials struct {
	Login        string `json:"login"`
	Password     string `json:"password"`
	Confirmation string `json:"confirmation,omitempty"`
}

type LoginResult struct {
	Account domain.Account `json:"account"`
	Token   string         `json:"token"`
}

type NameInput struct {
	Name string `json:"name"`
}

type RoleInput struct {
	Role domain.Role `json:"role"`
}

type ID struct {
	ID int64 `json:"id"`
}

type ValidationError string

func (e ValidationError) Error() string { return string(e) }

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrOwnRole            = errors.New("cannot change own role")
	ErrUnauthorized       = errors.New("authentication required")
)

type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (p Problem) Error() string {
	return p.Message
}

func (p Problem) Unwrap() error {
	switch p.Code {
	case "validation":
		return ValidationError(p.Message)
	case "invalid_credentials":
		return ErrInvalidCredentials
	case "unauthorized":
		return ErrUnauthorized
	case "own_role":
		return ErrOwnRole
	case "forbidden":
		return domain.ErrForbidden
	case "not_found":
		return domain.ErrNotFound
	case "duplicate":
		return domain.ErrDuplicate
	case "reference":
		return domain.ErrReference
	default:
		return nil
	}
}
