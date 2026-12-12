// Package domain describes the HR data and persistence errors shared by the application.
package domain

import (
	"errors"
	"time"
)

type Role string

const (
	Pending Role = "pending"
	HR      Role = "hr"
	Admin   Role = "admin"
)

func (role Role) Valid() bool {
	return role == Pending || role == HR || role == Admin
}

type Account struct {
	ID        int64
	Login     string
	Role      Role
	CreatedAt time.Time
}

type Session struct {
	Account Account
	CSRF    string
}

type Status string

const (
	Active    Status = "active"
	OnLeave   Status = "leave"
	Dismissed Status = "dismissed"
)

func (status Status) Valid() bool {
	return status == Active || status == OnLeave || status == Dismissed
}

type Employee struct {
	ID int64
	EmployeeDetails
	Department, Position string
}

type EmployeeDetails struct {
	Name, Number             string
	DepartmentID, PositionID int64
	Hired                    time.Time
	Status                   Status
}

type EmployeeSort string

const (
	ByName           EmployeeSort = "name"
	ByNameDescending EmployeeSort = "name-desc"
	NewestFirst      EmployeeSort = "recent"
	OldestFirst      EmployeeSort = "oldest"
)

func (sort EmployeeSort) Valid() bool {
	switch sort {
	case ByName, ByNameDescending, NewestFirst, OldestFirst:
		return true
	default:
		return false
	}
}

type EmployeeFilter struct {
	Search       string
	Status       Status
	Sort         EmployeeSort
	DepartmentID int64
}

type Directory string

const (
	Departments Directory = "departments"
	Positions   Directory = "positions"
)

func (directory Directory) Valid() bool {
	return directory == Departments || directory == Positions
}

type DirectoryItem struct {
	ID   int64
	Name string
}

type DepartmentCount struct {
	Name  string
	Count int64
}

type Statistics struct {
	Total, Active, Users int64
	Departments          []DepartmentCount
}

var (
	ErrNotFound  = errors.New("record not found")
	ErrDuplicate = errors.New("duplicate record")
	ErrReference = errors.New("foreign key constraint")
	ErrForbidden = errors.New("action forbidden")
)
