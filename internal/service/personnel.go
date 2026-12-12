package service

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hr-system/internal/contract"
	"hr-system/internal/domain"
)

type PersonnelStore interface {
	Employee(context.Context, int64) (domain.Employee, error)
	Employees(context.Context, domain.EmployeeFilter) ([]domain.Employee, error)
	CreateEmployee(context.Context, domain.EmployeeDetails) (int64, error)
	UpdateEmployee(context.Context, int64, domain.EmployeeDetails) error
	DeleteEmployee(context.Context, int64) error
	Directory(context.Context, domain.Directory) ([]domain.DirectoryItem, error)
	CreateDirectoryItem(context.Context, domain.Directory, string) error
	RenameDirectoryItem(context.Context, domain.Directory, int64, string) error
	DeleteDirectoryItem(context.Context, domain.Directory, int64) error
	Statistics(context.Context) (domain.Statistics, error)
}

type Personnel struct {
	store PersonnelStore
}

func NewPersonnel(store PersonnelStore) *Personnel { return &Personnel{store: store} }

var personnelPattern = regexp.MustCompile(`^[A-ZА-ЯЁ0-9][A-ZА-ЯЁ0-9-]{0,23}$`)

func employeeDetails(input contract.EmployeeInput, today string) (domain.EmployeeDetails, error) {
	var details domain.EmployeeDetails
	parts := strings.Fields(input.Name)
	name := strings.Join(parts, " ")
	if len(parts) < 2 || utf8.RuneCountInString(name) > 150 {
		return details, contract.ValidationError("Введите фамилию и имя, затем отчество при наличии. Используйте буквы, дефис или апостроф.")
	}
	for _, part := range parts {
		if !strings.ContainsFunc(part, unicode.IsLetter) || strings.ContainsFunc(part, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsMark(r) && !strings.ContainsRune("-'’", r)
		}) {
			return details, contract.ValidationError("Каждая часть ФИО должна содержать буквы. Допускаются дефис и апостроф.")
		}
	}
	number := strings.ToUpper(strings.TrimSpace(input.Number))
	if !personnelPattern.MatchString(number) {
		return details, contract.ValidationError("Табельный номер должен содержать от 1 до 24 русских или латинских букв, цифр или дефисов и начинаться с буквы или цифры.")
	}
	if input.DepartmentID <= 0 || input.PositionID <= 0 {
		return details, contract.ValidationError("Выберите подразделение и должность.")
	}
	received := strings.TrimSpace(input.Hired)
	hired, err := time.Parse(time.DateOnly, received)
	if err != nil || len(received) != 10 || received < contract.EarliestHireDate || received > today {
		return details, contract.ValidationError("Укажите дату приёма в допустимом диапазоне, с 01.01.1900 по сегодняшний день.")
	}
	if !input.Status.Valid() {
		return details, contract.ValidationError("Выберите статус из списка.")
	}
	return domain.EmployeeDetails{
		Name: name, Number: number, Hired: hired, Status: input.Status,
		DepartmentID: input.DepartmentID, PositionID: input.PositionID,
	}, nil
}

func (s *Personnel) Employee(ctx context.Context, id int64) (domain.Employee, error) {
	return s.store.Employee(ctx, id)
}

func (s *Personnel) Employees(ctx context.Context, filter domain.EmployeeFilter) ([]domain.Employee, error) {
	filter.Search = strings.TrimSpace(filter.Search)
	if filter.Sort == "" {
		filter.Sort = domain.ByName
	}
	if utf8.RuneCountInString(filter.Search) > 150 || strings.ContainsFunc(filter.Search, unicode.IsControl) ||
		(filter.Status != "" && !filter.Status.Valid()) || !filter.Sort.Valid() || filter.DepartmentID < 0 {
		return nil, contract.ValidationError("Проверьте поисковый запрос и выберите параметры из формы.")
	}
	return s.store.Employees(ctx, filter)
}

func (s *Personnel) SaveEmployee(ctx context.Context, id int64, input contract.EmployeeInput) (int64, error) {
	details, err := employeeDetails(input, time.Now().Format(time.DateOnly))
	if err != nil {
		return 0, err
	}
	if id == 0 {
		return s.store.CreateEmployee(ctx, details)
	}
	return id, s.store.UpdateEmployee(ctx, id, details)
}

func (s *Personnel) DeleteEmployee(ctx context.Context, id int64) error {
	return s.store.DeleteEmployee(ctx, id)
}

func (s *Personnel) Directory(ctx context.Context, directory domain.Directory) ([]domain.DirectoryItem, error) {
	return s.store.Directory(ctx, directory)
}

func (s *Personnel) SaveDirectoryItem(ctx context.Context, directory domain.Directory, id int64, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		return contract.ValidationError("Введите название длиной до 100 символов.")
	}
	if id == 0 {
		return s.store.CreateDirectoryItem(ctx, directory, name)
	}
	return s.store.RenameDirectoryItem(ctx, directory, id, name)
}

func (s *Personnel) DeleteDirectoryItem(ctx context.Context, directory domain.Directory, id int64) error {
	return s.store.DeleteDirectoryItem(ctx, directory, id)
}

func (s *Personnel) Statistics(ctx context.Context) (domain.Statistics, error) {
	return s.store.Statistics(ctx)
}
