package employee

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

// Level is the seniority of an employee; the empty value means it is not set.
type Level string

const (
	LevelJunior Level = "junior"
	LevelMiddle Level = "middle"
	LevelSenior Level = "senior"
)

// Levels lists the levels in ascending order.
func Levels() []Level {
	return []Level{LevelJunior, LevelMiddle, LevelSenior}
}

func ParseLevel(v string) (Level, bool) {
	if !slices.Contains(Levels(), Level(v)) {
		return "", false
	}
	return Level(v), true
}

// EmploymentStatus tells part-time from full-time employment; the empty value
// means it is not set.
type EmploymentStatus string

const (
	EmploymentPartTime EmploymentStatus = "part_time"
	EmploymentFullTime EmploymentStatus = "full_time"
)

func EmploymentStatuses() []EmploymentStatus {
	return []EmploymentStatus{EmploymentPartTime, EmploymentFullTime}
}

func ParseEmploymentStatus(v string) (EmploymentStatus, bool) {
	if !slices.Contains(EmploymentStatuses(), EmploymentStatus(v)) {
		return "", false
	}
	return EmploymentStatus(v), true
}

const maxPositionNameLength = 255

var (
	ErrInvalidLevel            = jobFieldError("Level", "oneof")
	ErrInvalidEmploymentStatus = jobFieldError("EmploymentStatus", "oneof")
	// ErrInvalidPosition refuses a position that does not exist in the tenant
	// of the employee.
	ErrInvalidPosition     = jobFieldError("Position", "oneof")
	ErrPositionNameTooLong = jobFieldError("Position", "max")
)

func jobFieldError(field string, reason serrors.Reason) error {
	return serrors.NewInvalid("invalid employee " + field).WithFields(serrors.FieldViolation{
		Field:  field,
		Reason: reason,
		Message: serrors.Message{
			ID:   "ValidationErrors." + string(reason),
			Args: map[string]serrors.Value{"Field": serrors.Reference(serrors.Message{ID: "Employees.Public." + field + ".Label"})},
		},
	})
}

// PositionNames trims the submitted position names and drops blanks and
// duplicates. The result is sorted and never nil.
func PositionNames(submitted []string) []string {
	names := make([]string, 0, len(submitted))
	for _, name := range submitted {
		if name = strings.TrimSpace(name); name != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// validateJobInfo returns the refused job fields by their form name.
func validateJobInfo(level Level, status EmploymentStatus, positions []string) map[string]error {
	errs := make(map[string]error)
	if _, ok := ParseLevel(string(level)); level != "" && !ok {
		errs["Level"] = ErrInvalidLevel
	}
	if _, ok := ParseEmploymentStatus(string(status)); status != "" && !ok {
		errs["EmploymentStatus"] = ErrInvalidEmploymentStatus
	}
	for _, name := range PositionNames(positions) {
		if utf8.RuneCountInString(name) > maxPositionNameLength {
			errs["Position"] = ErrPositionNameTooLong
		}
	}
	return errs
}

func jobInfoError(level Level, status EmploymentStatus, positions []string) error {
	errs := validateJobInfo(level, status, positions)
	for _, field := range []string{"Level", "EmploymentStatus", "Position"} {
		if err := errs[field]; err != nil {
			return err
		}
	}
	return nil
}
