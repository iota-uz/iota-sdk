// Package crud provides this package.
package crud

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-faster/errors"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
)

type SortBy = repo.SortBy[string]
type Filter = repo.FieldFilter[string]

// FindParams selects entities.
//
// Filters, SortBy and Joins are set by code only: a request decoded into
// FindParams never fills them.
type FindParams struct {
	Query   string
	Filters []Filter `form:"-"`
	Limit   int
	Offset  int
	SortBy  SortBy       `form:"-"`
	Joins   *JoinOptions `form:"-"`
}

// QueryOption configures optional query parameters
type QueryOption func(*queryOptions)

// queryOptions holds optional query configuration
type queryOptions struct {
	joins     *JoinOptions
	keyValues []FieldValue
}

// WithJoins adds JOIN clauses to the query
func WithJoins(joins *JoinOptions) QueryOption {
	return func(opts *queryOptions) {
		opts.joins = joins
	}
}

// WithKeyValues specifies all primary key field values for queries.
func WithKeyValues(keyValues ...FieldValue) QueryOption {
	return func(opts *queryOptions) {
		opts.keyValues = keyValues
	}
}

// applyOptions applies query options and returns the effective queryOptions
func applyOptions(options []QueryOption) *queryOptions {
	opts := &queryOptions{}
	for _, option := range options {
		option(opts)
	}
	return opts
}

func getSchemaDefaultJoins[TEntity any](schema Schema[TEntity]) *JoinOptions {
	if schemaWithJoins, ok := schema.(SchemaWithJoins[TEntity]); ok {
		return schemaWithJoins.DefaultJoins()
	}
	if schemaWithRelations, ok := schema.(SchemaWithRelations[TEntity]); ok {
		relations := schemaWithRelations.Relations()
		if len(relations) > 0 {
			// Recursively discover all nested relations (including nested BelongsTo and HasMany)
			allRelations := BuildRelationsRecursive(relations)
			tableName := schema.Name()
			return &JoinOptions{
				Joins:         BuildRelationJoinClauses(tableName, allRelations),
				SelectColumns: append([]string{tableName + ".*"}, BuildRelationSelectColumns(tableName, allRelations)...),
			}
		}
	}
	return nil
}

type Repository[TEntity any] interface {
	GetAll(ctx context.Context) ([]TEntity, error)
	Get(ctx context.Context, value FieldValue, options ...QueryOption) (TEntity, error)
	Exists(ctx context.Context, value FieldValue, options ...QueryOption) (bool, error)
	Count(ctx context.Context, filters *FindParams) (int64, error)
	List(ctx context.Context, params *FindParams) ([]TEntity, error)
	Create(ctx context.Context, values []FieldValue) (TEntity, error)
	Update(ctx context.Context, values []FieldValue) (TEntity, error)
	Delete(ctx context.Context, value FieldValue, options ...QueryOption) (TEntity, error)
}

func DefaultRepository[TEntity any](
	schema Schema[TEntity],
) Repository[TEntity] {
	// Initialize fieldMap correctly for generic repository
	fieldMap := make(map[string]string)
	for _, f := range schema.Fields().Fields() {
		fieldMap[f.Name()] = f.Name() // Map field name to itself for generic columns
	}
	return &repository[TEntity]{
		schema:   schema,
		fieldMap: fieldMap,
	}
}

type repository[TEntity any] struct {
	schema   Schema[TEntity]
	fieldMap map[string]string
}

// persistableFieldNames returns field names that correspond to actual database columns,
// excluding virtual fields that are computed or populated via JOINs.
func (r *repository[TEntity]) persistableFieldNames() []string {
	allFields := r.schema.Fields().Fields()
	names := make([]string, 0, len(allFields))
	for _, f := range allFields {
		if !f.Virtual() {
			names = append(names, f.Name())
		}
	}
	return names
}

func (r *repository[TEntity]) GetAll(ctx context.Context) ([]TEntity, error) {
	if SchemaTenantField(r.schema) != "" {
		params, err := r.scopeParams(ctx, nil)
		if err != nil {
			return nil, errors.Wrap(err, "failed to scope GetAll by tenant")
		}
		return r.list(ctx, params)
	}

	// Check if schema has relations that need to be loaded
	effectiveJoins := getSchemaDefaultJoins(r.schema)

	// If JOINs present, use JOIN query path
	if effectiveJoins != nil && len(effectiveJoins.Joins) > 0 {
		return r.getAllWithJoins(ctx, effectiveJoins)
	}

	// Simple query without JOINs
	query := fmt.Sprintf("SELECT * FROM %s", r.schema.Name())
	return r.queryEntities(ctx, query)
}

// getAllWithJoins is the internal implementation for GetAll with JOINs
func (r *repository[TEntity]) getAllWithJoins(ctx context.Context, joins *JoinOptions) ([]TEntity, error) {
	const op = serrors.Op("repository.getAllWithJoins")

	baseQuery, err := r.buildJoinQuery(&FindParams{Joins: joins})
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	entities, err := r.queryEntities(ctx, baseQuery)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return entities, nil
}

func (r *repository[TEntity]) Get(ctx context.Context, value FieldValue, options ...QueryOption) (TEntity, error) {
	var zero TEntity

	opts := applyOptions(options)

	// Use keyValues option if provided, otherwise use single value parameter
	keyValues := opts.keyValues
	if len(keyValues) == 0 && value != nil {
		keyValues = []FieldValue{value}
	}

	// Validate key values are provided
	if len(keyValues) == 0 {
		return zero, errors.New("no key values provided for Get")
	}

	keyValues, err := r.scopeKeyValues(ctx, keyValues)
	if err != nil {
		return zero, errors.Wrap(err, "failed to scope Get by tenant")
	}

	// Merge schema default JOINs with request JOINs
	effectiveJoins := MergeJoinOptions(getSchemaDefaultJoins(r.schema), opts.joins)

	// If JOINs present, use JOIN query path
	if effectiveJoins != nil && len(effectiveJoins.Joins) > 0 {
		return r.getWithJoins(ctx, keyValues, effectiveJoins)
	}

	// Build WHERE clause with all key values
	whereClauses := make([]string, len(keyValues))
	args := make([]any, len(keyValues))
	for i, kv := range keyValues {
		whereClauses[i] = fmt.Sprintf("%s = $%d", kv.Field().Name(), i+1)
		args[i] = kv.Value()
	}
	whereClause := strings.Join(whereClauses, " AND ")

	query := fmt.Sprintf(
		"SELECT * FROM %s WHERE %s",
		r.schema.Name(),
		whereClause,
	)

	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return zero, errors.Wrap(err, "failed to get entity")
	}
	if len(entities) == 0 {
		return zero, errors.New("entity not found")
	}

	return entities[0], nil
}

// getWithJoins is the internal implementation for Get with JOINs
func (r *repository[TEntity]) getWithJoins(ctx context.Context, keyValues []FieldValue, joins *JoinOptions) (TEntity, error) {
	const op = serrors.Op("repository.getWithJoins")
	var zero TEntity

	query, err := r.buildGetWithJoinsQuery(keyValues, &FindParams{Joins: joins})
	if err != nil {
		return zero, serrors.Wrap(op, err)
	}

	args := make([]any, len(keyValues))
	for i, kv := range keyValues {
		args[i] = kv.Value()
	}

	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return zero, serrors.Wrap(op, err)
	}
	if len(entities) == 0 {
		return zero, serrors.New(serrors.NotFound, "entity not found").WithOp(op)
	}

	return entities[0], nil
}

func (r *repository[TEntity]) Exists(ctx context.Context, value FieldValue, options ...QueryOption) (bool, error) {
	opts := applyOptions(options)

	// Use keyValues option if provided, otherwise use single value parameter
	keyValues := opts.keyValues
	if len(keyValues) == 0 && value != nil {
		keyValues = []FieldValue{value}
	}

	// Validate key values are provided
	if len(keyValues) == 0 {
		return false, errors.New("no key values provided for Exists")
	}

	keyValues, err := r.scopeKeyValues(ctx, keyValues)
	if err != nil {
		return false, errors.Wrap(err, "failed to scope Exists by tenant")
	}

	// Merge schema default JOINs with request JOINs
	effectiveJoins := MergeJoinOptions(getSchemaDefaultJoins(r.schema), opts.joins)

	// If JOINs present, use JOIN query path
	if effectiveJoins != nil && len(effectiveJoins.Joins) > 0 {
		return r.existsWithJoins(ctx, keyValues, effectiveJoins)
	}

	// Build WHERE clause with all key values
	whereClauses := make([]string, len(keyValues))
	args := make([]any, len(keyValues))
	for i, kv := range keyValues {
		whereClauses[i] = fmt.Sprintf("%s = $%d", kv.Field().Name(), i+1)
		args[i] = kv.Value()
	}
	whereClause := strings.Join(whereClauses, " AND ")

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return false, errors.Wrap(err, "failed to get transaction")
	}

	base := fmt.Sprintf(
		"SELECT 1 FROM %s WHERE %s",
		r.schema.Name(),
		whereClause,
	)
	query := repo.Exists(base)

	exists := false
	if err := tx.QueryRow(ctx, query, args...).Scan(&exists); err != nil {
		return false, errors.Wrap(err, "failed to check if entity exists")
	}
	return exists, nil
}

// existsWithJoins is the internal implementation for Exists with JOINs
func (r *repository[TEntity]) existsWithJoins(ctx context.Context, keyValues []FieldValue, joins *JoinOptions) (bool, error) {
	const op = serrors.Op("repository.existsWithJoins")

	tx, err := composables.UseTx(ctx)
	if err != nil {
		return false, serrors.Wrap(op, err)
	}

	query, err := r.buildExistsWithJoinsQuery(keyValues, &FindParams{Joins: joins})
	if err != nil {
		return false, serrors.Wrap(op, err)
	}

	args := make([]any, len(keyValues))
	for i, kv := range keyValues {
		args[i] = kv.Value()
	}

	exists := false
	if err := tx.QueryRow(ctx, query, args...).Scan(&exists); err != nil {
		return false, serrors.FromDB(op, err)
	}

	return exists, nil
}

func (r *repository[TEntity]) buildExistsWithJoinsQuery(keyValues []FieldValue, params *FindParams) (string, error) {
	if err := params.Joins.Validate(); err != nil {
		return "", errors.Wrap(err, "invalid join options")
	}

	baseQuery := fmt.Sprintf("SELECT 1 FROM %s", r.schema.Name())

	joinClauses := params.Joins.ToSQL()
	parts := make([]string, 0, 2+len(joinClauses))
	parts = append(parts, baseQuery)
	parts = append(parts, joinClauses...)

	whereClauses := make([]string, len(keyValues))
	for i, kv := range keyValues {
		whereClauses[i] = fmt.Sprintf("%s.%s = $%d", r.schema.Name(), kv.Field().Name(), i+1)
	}
	whereClause := strings.Join(whereClauses, " AND ")
	parts = append(parts, repo.JoinWhere(whereClause))

	innerQuery := repo.Join(parts...)
	return repo.Exists(innerQuery), nil
}

func (r *repository[TEntity]) Count(ctx context.Context, params *FindParams) (int64, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return 0, errors.Wrap(err, "failed to get transaction")
	}

	params, err = r.scopeParams(ctx, params)
	if err != nil {
		return 0, errors.Wrap(err, "failed to scope count by tenant")
	}

	whereClauses, args, err := r.buildFilters(params)
	if err != nil {
		return 0, errors.Wrap(err, "failed to build filters for count")
	}

	baseQuery := fmt.Sprintf("SELECT COUNT(*) FROM %s", r.schema.Name())

	query := baseQuery
	if len(whereClauses) > 0 {
		query = repo.Join(query, repo.JoinWhere(whereClauses...))
	}

	var count int64
	err = tx.QueryRow(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, errors.Wrap(err, "failed to count entities")
	}

	return count, nil
}

func (r *repository[TEntity]) List(ctx context.Context, params *FindParams) ([]TEntity, error) {
	params, err := r.scopeParams(ctx, params)
	if err != nil {
		return nil, errors.Wrap(err, "failed to scope list by tenant")
	}
	return r.list(ctx, params)
}

// list runs a List query with params as given; callers apply tenant scoping.
func (r *repository[TEntity]) list(ctx context.Context, params *FindParams) ([]TEntity, error) {
	if params == nil {
		params = &FindParams{}
	}

	// Merge schema default JOINs with request params.Joins
	effectiveJoins := MergeJoinOptions(getSchemaDefaultJoins(r.schema), params.Joins)

	// Update params with merged JOINs if we have any
	if effectiveJoins != nil && len(effectiveJoins.Joins) > 0 {
		paramsCopy := *params
		paramsCopy.Joins = effectiveJoins
		params = &paramsCopy
	}

	// Handle JOIN queries if Joins is present
	if params.Joins != nil && len(params.Joins.Joins) > 0 {
		return r.listWithJoins(ctx, params)
	}

	// Original implementation for non-JOIN queries
	whereClauses, args, err := r.buildFilters(params)
	if err != nil {
		return nil, errors.Wrap(err, "failed to build filters for list")
	}

	baseQuery := fmt.Sprintf("SELECT * FROM %s", r.schema.Name())
	query := baseQuery
	if len(whereClauses) > 0 {
		query = repo.Join(query, repo.JoinWhere(whereClauses...))
	}
	query = repo.Join(
		query,
		params.SortBy.ToSQL(r.fieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)

	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to list entities")
	}

	return entities, nil
}

func (r *repository[TEntity]) listWithJoins(ctx context.Context, params *FindParams) ([]TEntity, error) {
	const op = serrors.Op("repository.listWithJoins")

	baseQuery, err := r.buildJoinQuery(params)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	whereClauses, args, err := r.buildFilters(params)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	query := baseQuery
	if len(whereClauses) > 0 {
		query = repo.Join(query, repo.JoinWhere(whereClauses...))
	}

	query = repo.Join(
		query,
		params.SortBy.ToSQL(r.fieldMap),
		repo.FormatLimitOffset(params.Limit, params.Offset),
	)

	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	return entities, nil
}

func (r *repository[TEntity]) Create(ctx context.Context, values []FieldValue) (TEntity, error) {
	var zero TEntity

	values, err := r.scopeValues(ctx, values)
	if err != nil {
		return zero, errors.Wrap(err, "failed to scope create by tenant")
	}

	columns := make([]string, 0, len(values))
	args := make([]any, 0, len(values))

	for _, fv := range values {
		field := fv.Field()
		value := fv.Value()
		if field.Virtual() {
			continue
		}
		if field.Key() && fv.IsZero() {
			continue
		}
		columns = append(columns, field.Name())
		args = append(args, value)
	}

	if len(columns) == 0 {
		return zero, errors.New("no fields to create for entity")
	}

	query := repo.Insert(r.schema.Name(), columns, r.persistableFieldNames()...)
	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return zero, errors.Wrap(err, "failed to create entity")
	}
	if len(entities) != 1 {
		return zero, errors.Errorf("unexpected insert result count: %d", len(entities))
	}
	return entities[0], nil
}

func (r *repository[TEntity]) Update(ctx context.Context, values []FieldValue) (TEntity, error) {
	var zero TEntity

	tenantField, tenantID, err := tenantScope(ctx, r.schema)
	if err != nil {
		return zero, errors.Wrap(err, "failed to scope update by tenant")
	}

	keyFields := r.schema.Fields().KeyFields()
	keyValues := make(map[string]FieldValue)

	updates := make([]string, 0, len(values))
	args := make([]any, 0, len(values))

	for _, fv := range values {
		field := fv.Field()
		val := fv.Value()
		if field.Key() {
			keyValues[field.Name()] = fv
			continue
		}
		if field.Virtual() {
			continue
		}
		if tenantField != nil && field.Name() == tenantField.Name() {
			// The tenant column is never rewritten; it only scopes the WHERE clause.
			continue
		}
		updates = append(updates, field.Name())
		args = append(args, val)
	}

	// Validate all key fields are present and non-zero
	for _, keyField := range keyFields {
		keyValue, exists := keyValues[keyField.Name()]
		if !exists || keyValue.IsZero() {
			return zero, fmt.Errorf("missing or zero value for primary key field: %s", keyField.Name())
		}
	}

	// Build WHERE clause with all key fields
	whereClauses := make([]string, 0, len(keyFields)+1)
	baseIdx := len(args)
	for i, keyField := range keyFields {
		whereClauses = append(whereClauses, fmt.Sprintf("%s = $%d", keyField.Name(), baseIdx+i+1))
		args = append(args, keyValues[keyField.Name()].Value())
	}
	if tenantField != nil {
		if tenantField.Key() {
			// Composite key containing the tenant: bind the context tenant, not the submitted one.
			for i, keyField := range keyFields {
				if keyField.Name() == tenantField.Name() {
					args[baseIdx+i] = tenantID
				}
			}
		} else {
			whereClauses = append(whereClauses, fmt.Sprintf("%s = $%d", tenantField.Name(), len(args)+1))
			args = append(args, tenantID)
		}
	}
	whereClause := strings.Join(whereClauses, " AND ")

	query := repo.Update(r.schema.Name(), updates, whereClause) + " RETURNING *"
	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return zero, errors.Wrap(err, "failed to update entity")
	}
	if len(entities) != 1 {
		return zero, errors.Errorf("unexpected update result count: %d", len(entities))
	}
	return entities[0], nil
}

func (r *repository[TEntity]) Delete(ctx context.Context, value FieldValue, options ...QueryOption) (TEntity, error) {
	var zero TEntity

	opts := applyOptions(options)

	// Use keyValues option if provided, otherwise use single value parameter
	keyValues := opts.keyValues
	if len(keyValues) == 0 && value != nil {
		keyValues = []FieldValue{value}
	}

	// Validate key values are provided
	if len(keyValues) == 0 {
		return zero, errors.New("no key values provided for Delete")
	}

	keyValues, err := r.scopeKeyValues(ctx, keyValues)
	if err != nil {
		return zero, errors.Wrap(err, "failed to scope Delete by tenant")
	}

	// Build WHERE clause with all key values
	whereClauses := make([]string, len(keyValues))
	args := make([]any, len(keyValues))
	for i, kv := range keyValues {
		whereClauses[i] = fmt.Sprintf("%s = $%d", kv.Field().Name(), i+1)
		args[i] = kv.Value()
	}
	whereClause := strings.Join(whereClauses, " AND ")

	query := fmt.Sprintf(
		"DELETE FROM %s WHERE %s RETURNING *",
		r.schema.Name(),
		whereClause,
	)

	entities, err := r.queryEntities(ctx, query, args...)
	if err != nil {
		return zero, errors.Wrap(err, "failed to delete entity")
	}
	if len(entities) == 0 {
		return zero, errors.New("entity not found")
	}
	if len(entities) > 1 {
		return zero, errors.New("multiple entities deleted")
	}

	return entities[0], nil
}

func (r *repository[TEntity]) buildFilters(params *FindParams) ([]string, []any, error) {
	where := make([]string, 0)
	args := make([]any, 0)
	currentArgIdx := 1

	hasJoins := params.Joins != nil && len(params.Joins.Joins) > 0

	for _, filter := range params.Filters {
		column, ok := r.fieldMap[filter.Column]
		if !ok {
			return nil, nil, errors.Wrap(fmt.Errorf("unknown filter field: %v", filter.Column), "invalid filter")
		}

		if hasJoins {
			column = fmt.Sprintf("%s.%s", r.schema.Name(), column)
		}

		where = append(where, filter.Filter.String(column, currentArgIdx))
		filterValues := filter.Filter.Value()
		args = append(args, filterValues...)
		currentArgIdx += len(filterValues)
	}

	if params.Query != "" {
		searchClauses := make([]string, 0)
		for _, sf := range r.schema.Fields().Searchable() {
			var searchClause string
			fieldName := sf.Name()
			if hasJoins {
				fieldName = fmt.Sprintf("%s.%s", r.schema.Name(), fieldName)
			}
			if sf.Type() == JSONFieldType {
				// Cast JSONB to text before applying LOWER for JSON fields
				searchClause = fmt.Sprintf("LOWER(%s::text) LIKE $%d", fieldName, currentArgIdx)
			} else {
				// Use regular LOWER for string fields
				searchClause = fmt.Sprintf("LOWER(%s) LIKE $%d", fieldName, currentArgIdx)
			}
			searchClauses = append(searchClauses, searchClause)
		}
		if len(searchClauses) > 0 {
			where = append(where, "("+strings.Join(searchClauses, " OR ")+")")
			args = append(args, "%"+strings.ToLower(params.Query)+"%")
		}
	}

	return where, args, nil
}

// buildJoinQueryBase builds the base SELECT query with JOIN clauses.
// Returns the base query string without WHERE, ORDER BY, or LIMIT/OFFSET.
// SECURITY WARNING: This method does NOT apply filtering.
// Callers are responsible for adding all necessary WHERE clauses via params.
func (r *repository[TEntity]) buildJoinQueryBase(params *FindParams) (string, error) {
	if err := params.Joins.Validate(); err != nil {
		return "", errors.Wrap(err, "invalid join options")
	}

	selectClause := "*"
	if len(params.Joins.SelectColumns) > 0 {
		selectClause = strings.Join(params.Joins.SelectColumns, ", ")
	}

	baseQuery := fmt.Sprintf("SELECT %s FROM %s", selectClause, r.schema.Name())

	joinClauses := params.Joins.ToSQL()
	parts := make([]string, 0, 1+len(joinClauses))
	parts = append(parts, baseQuery)
	parts = append(parts, joinClauses...)

	return repo.Join(parts...), nil
}

// buildJoinQuery builds a SELECT query with JOIN clauses
func (r *repository[TEntity]) buildJoinQuery(params *FindParams) (string, error) {
	return r.buildJoinQueryBase(params)
}

func (r *repository[TEntity]) buildGetWithJoinsQuery(keyValues []FieldValue, params *FindParams) (string, error) {
	baseQuery, err := r.buildJoinQueryBase(params)
	if err != nil {
		return "", err
	}

	whereClauses := make([]string, len(keyValues))
	for i, kv := range keyValues {
		whereClauses[i] = fmt.Sprintf("%s.%s = $%d", r.schema.Name(), kv.Field().Name(), i+1)
	}
	whereClause := strings.Join(whereClauses, " AND ")

	return repo.Join(baseQuery, repo.JoinWhere(whereClause)), nil
}

func (r *repository[TEntity]) queryEntities(ctx context.Context, query string, args ...any) ([]TEntity, error) {
	tx, err := composables.UseTx(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get transaction")
	}

	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, errors.Wrap(err, "failed to execute query")
	}
	defer rows.Close()

	columnDescriptions := rows.FieldDescriptions()
	columnOrder := make([]Field, len(columnDescriptions))
	for i, col := range columnDescriptions {
		f, err := r.schema.Fields().Field(col.Name)
		if err != nil {
			f = newDynamicFieldFromOID(col.Name, col.DataTypeOID)
		}
		columnOrder[i] = f
	}

	var fvs [][]FieldValue
	for rows.Next() {
		rawValues := make([]any, len(columnOrder))
		scanTargets := make([]any, len(columnOrder))
		for i := range rawValues {
			scanTargets[i] = &rawValues[i]
		}
		if err := rows.Scan(scanTargets...); err != nil {
			return nil, errors.Wrap(err, "failed to scan entity row")
		}

		var values []FieldValue
		for i, val := range rawValues {
			fv := columnOrder[i].Value(val)
			values = append(values, fv)
		}
		fvs = append(fvs, values)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "row iteration error")
	}

	entities, err := r.schema.Mapper().ToEntities(ctx, fvs...)

	if err != nil {
		return nil, errors.Wrap(err, "failed to convert entities")
	}

	return entities, nil
}
