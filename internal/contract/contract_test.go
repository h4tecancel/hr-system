package contract

import (
	"errors"
	"testing"

	"hr-system/internal/domain"
)

func TestProblemUnwrap(t *testing.T) {
	const message = "Сообщение для пользователя"
	for _, tc := range []struct {
		code string
		want error
	}{
		{"validation", ValidationError(message)},
		{"invalid_credentials", ErrInvalidCredentials},
		{"unauthorized", ErrUnauthorized},
		{"own_role", ErrOwnRole},
		{"forbidden", domain.ErrForbidden},
		{"not_found", domain.ErrNotFound},
		{"duplicate", domain.ErrDuplicate},
		{"reference", domain.ErrReference},
		{"internal", nil},
	} {
		t.Run(tc.code, func(t *testing.T) {
			problem := Problem{Code: tc.code, Message: message}
			if problem.Error() != message || !errors.Is(errors.Unwrap(problem), tc.want) {
				t.Fatalf("problem message = %q, underlying error = %v", problem.Error(), errors.Unwrap(problem))
			}
		})
	}
}
