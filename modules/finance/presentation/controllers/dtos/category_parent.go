package dtos

import "github.com/google/uuid"

func parseCategoryParent(value string) (uuid.UUID, error) {
	if value == "" {
		return uuid.Nil, nil
	}
	return uuid.Parse(value)
}

func categoryFieldLabel(resource, field string) string {
	if field == "ParentID" {
		return "CategoryHierarchy.Parent"
	}
	return resource + ".Single." + field
}
