package viewmodels

import (
	"slices"
	"strings"
)

type CategoryOption struct {
	ID       string
	Name     string
	ParentID string
}

type CategoryOptionGroup struct {
	Root     CategoryOption
	Children []CategoryOption
}

func GroupCategoryOptions(options []CategoryOption) []CategoryOptionGroup {
	var groups []CategoryOptionGroup
	children := make(map[string][]CategoryOption)
	for _, option := range options {
		if option.ParentID != "" {
			children[option.ParentID] = append(children[option.ParentID], option)
		}
	}
	for _, option := range options {
		if option.ParentID == "" {
			group := CategoryOptionGroup{Root: option, Children: children[option.ID]}
			slices.SortStableFunc(group.Children, compareCategoryOptions)
			groups = append(groups, group)
		}
	}
	slices.SortStableFunc(groups, func(a, b CategoryOptionGroup) int { return compareCategoryOptions(a.Root, b.Root) })
	return groups
}

func compareCategoryOptions(a, b CategoryOption) int {
	if order := strings.Compare(a.Name, b.Name); order != 0 {
		return order
	}
	return strings.Compare(a.ID, b.ID)
}

func CategoryOptions[T interface{ CategoryOption() CategoryOption }](categories []T) []CategoryOption {
	options := make([]CategoryOption, 0, len(categories))
	for _, category := range categories {
		options = append(options, category.CategoryOption())
	}
	return options
}
