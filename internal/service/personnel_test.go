package service

import (
	"errors"
	"testing"
	"time"

	"hr-system/internal/contract"
	"hr-system/internal/domain"
)

func TestEmployeeDetails(t *testing.T) {
	valid := contract.EmployeeInput{
		Name: "  Ёлкин  Михаил-Олег  ", Number: " hr-19 ", Hired: "2024-02-29",
		Status: domain.Active, DepartmentID: 1, PositionID: 2,
	}
	details, err := employeeDetails(valid, "2024-02-29")
	if err != nil {
		t.Fatal(err)
	}
	if details.Name != "Ёлкин Михаил-Олег" || details.Number != "HR-19" ||
		details.Hired.Format(time.DateOnly) != "2024-02-29" {
		t.Fatalf("unexpected normalized employee: %+v", details)
	}
	cases := []struct {
		name   string
		modify func(*contract.EmployeeInput)
	}{
		{"punctuation in place of name", func(in *contract.EmployeeInput) { in.Name = "Смирнов --" }},
		{"invalid personnel number", func(in *contract.EmployeeInput) { in.Number = "HR_19" }},
		{"future date", func(in *contract.EmployeeInput) { in.Hired = "2024-03-01" }},
		{"invalid date", func(in *contract.EmployeeInput) { in.Hired = "2023-02-29" }},
		{"date before minimum", func(in *contract.EmployeeInput) { in.Hired = "1899-12-31" }},
		{"invalid status", func(in *contract.EmployeeInput) { in.Status = "unknown" }},
		{"missing position", func(in *contract.EmployeeInput) { in.PositionID = 0 }},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			input := valid
			test.modify(&input)
			var validation contract.ValidationError
			if _, err := employeeDetails(input, "2024-02-29"); !errors.As(err, &validation) {
				t.Fatalf("expected validation error, got %v", err)
			}
		})
	}
}
