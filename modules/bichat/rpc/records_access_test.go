package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/bichat/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/bichat/services"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	corepersistence "github.com/iota-uz/iota-sdk/modules/core/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/pkg/bichat/domain"
	"github.com/iota-uz/iota-sdk/pkg/bichat/records"
	bichatservices "github.com/iota-uz/iota-sdk/pkg/bichat/services"
	bichatsql "github.com/iota-uz/iota-sdk/pkg/bichat/sql"
	reporttools "github.com/iota-uz/iota-sdk/pkg/bichat/tools/reporting"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/iota-uz/iota-sdk/pkg/reporting"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../../../"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

type cannedReport struct {
	result *bichatsql.QueryResult
	calls  int
}

func (e *cannedReport) ExecuteQuery(context.Context, string, []any, time.Duration) (*bichatsql.QueryResult, error) {
	e.calls++
	return e.result, nil
}

// onlyFor is a right that some of the readers have.
type onlyFor []uint

func (ids onlyFor) report(ctx context.Context, _ string) error {
	reader, err := composables.UseUser(ctx)
	if err != nil || !slices.Contains(ids, reader.ID()) {
		return errors.New("no permission")
	}
	return nil
}

func (onlyFor) Kinds() []records.Kind { return []records.Kind{{Name: "policy"}} }

func (ids onlyFor) Resolve(ctx context.Context, refs []records.Ref) (map[records.Ref]string, error) {
	out := map[records.Ref]string{}
	for _, ref := range refs {
		if ids.report(ctx, "") == nil {
			out[ref] = "/policies/" + ref.ID
		}
	}
	return out, nil
}

// sharedAnswer is a chat with one report in it, stored in Postgres the way the
// chat stores it, and the people around it.
type sharedAnswer struct {
	env                                 *itf.TestEnvironment
	repo                                *persistence.PostgresChatRepository
	owner, member, clerk, left, outside user.User
	session                             domain.Session
	artifact                            domain.Artifact
	executor                            *cannedReport
	call                                func(ctx context.Context, method string, params any) (any, error)
}

func newSharedAnswer(t *testing.T) *sharedAnswer {
	t.Helper()
	env := itf.Setup(t, itf.WithComponents(modules.Components()...))
	s := &sharedAnswer{env: env, repo: persistence.NewPostgresChatRepository().(*persistence.PostgresChatRepository)}
	users := corepersistence.NewUserRepository(corepersistence.NewUploadRepository())
	person := func(name string) user.User {
		created, err := users.Create(env.Ctx, user.New(name, "Reader", internet.MustParseEmail(name+uuid.NewString()[:8]+"@example.com"), user.UILanguageEN, user.WithTenantID(env.Tenant.ID)))
		require.NoError(t, err)
		return created
	}
	s.owner, s.member, s.clerk, s.left, s.outside = person("owner"), person("member"), person("clerk"), person("left"), person("outside")

	var err error
	s.session, err = domain.NewSession(domain.SessionSpec{TenantID: env.Tenant.ID, OwnerUserID: int64(s.owner.ID()), Title: "Portfolio"})
	require.NoError(t, err)
	require.NoError(t, s.repo.CreateSession(env.Ctx, s.session))
	for _, member := range []user.User{s.member, s.clerk, s.left} {
		command, err := domain.NewSessionMemberUpsert(domain.SessionMemberUpsertSpec{SessionID: s.session.ID(), UserID: int64(member.ID()), Role: domain.SessionMemberRoleViewer})
		require.NoError(t, err)
		require.NoError(t, s.repo.UpsertSessionMember(env.Ctx, command))
	}
	removal, err := domain.NewSessionMemberRemoval(domain.SessionMemberRemovalSpec{SessionID: s.session.ID(), UserID: int64(s.left.ID())})
	require.NoError(t, err)
	require.NoError(t, s.repo.RemoveSessionMember(env.Ctx, removal))

	catalog, err := reporting.NewCatalog(reporting.Dataset{ID: "written", Version: "v1", SourceSQL: "SELECT 1", Grain: "a policy", Population: "all", DateBasis: "issued", Timezone: "Asia/Tashkent", PeriodParameterType: "date",
		Dimensions: []reporting.Field{{Name: "issued", Type: "date"}, {Name: "number", Type: "string"}, {Name: "policy_id", Type: "string"}},
		Measures:   []reporting.Measure{{Field: reporting.Field{Name: "policies", Type: "number"}, Aggregation: "count", Unit: "records"}},
		Records:    reporting.RecordView{Columns: []string{"number"}, Links: []reporting.RecordLink{{Column: "number", IDColumn: "policy_id", Kind: "policy"}}},
	})
	require.NoError(t, err)
	s.executor = &cannedReport{result: &bichatsql.QueryResult{Columns: []string{"policies", "_report_population_count"}, ColumnTypes: []string{"number", "number"}, RowCount: 1, Rows: [][]any{{"1", "1"}}}}
	out, err := reporttools.NewSemanticReportTool(catalog, s.executor, t.TempDir(), "/exports").CallStructured(env.Ctx, `{"title":"Policies","dataset":"written","version":"v1","mode":"aggregate","measures":["policies"],"dimensions":[],"period":{"start":"2026-01-01","end_exclusive":"2026-07-01"}}`)
	require.NoError(t, err)
	require.Len(t, out.Artifacts, 2)
	metadata := out.Artifacts[1].Metadata
	// A result table of the same chat, so both kinds of links are read at once.
	metadata[records.MetadataLinks] = []any{map[string]any{"column": "policies", "id_column": "policies", "kind": "policy"}}
	s.artifact = domain.NewArtifact(domain.WithArtifactTenantID(env.Tenant.ID), domain.WithArtifactSessionID(s.session.ID()), domain.WithArtifactType(domain.ArtifactTypeTable), domain.WithArtifactName("Policies"), domain.WithArtifactMetadata(metadata))
	require.NoError(t, s.repo.SaveArtifact(env.Ctx, s.artifact))
	s.executor.result = &bichatsql.QueryResult{Columns: []string{"number", "policy_id", "_records_count", "_records_total"}, ColumnTypes: []string{"string", "string", "string", "string"}, RowCount: 1, Rows: [][]any{{"P-1", "id-1", "1", "1"}}}
	s.executor.calls = 0

	chat, err := services.NewChatService(s.repo, nil, nil, nil, nil)
	require.NoError(t, err)
	allowed := onlyFor{s.owner.ID(), s.member.ID(), s.left.ID(), s.outside.ID()}
	methods := NewRouter(chat, chat, chat, chat, chat, bichatservices.NewArtifactService(s.repo, nil, nil), nil,
		WithRecordLinks(allowed), WithReportRecords(reporttools.NewReportRecords(catalog, s.executor, allowed.report, allowed))).Config().Methods
	s.call = func(ctx context.Context, method string, params any) (any, error) {
		raw, err := json.Marshal(params)
		require.NoError(t, err)
		return methods[method].Handler(ctx, raw)
	}
	return s
}

func (s *sharedAnswer) as(reader user.User) context.Context {
	return composables.WithUser(s.env.Ctx, reader)
}

func (s *sharedAnswer) open(ctx context.Context) (ArtifactRecordsResult, error) {
	out, err := s.call(ctx, "bichat.artifact.records", ArtifactRecordsParams{ID: s.artifact.ID().String(), Row: 0, Measure: "policies"})
	if err != nil {
		return ArtifactRecordsResult{}, err
	}
	return out.(ArtifactRecordsResult), nil
}

// The records behind a figure open for the people of the chat only, whatever
// rights to the report the others have.
//
// Falsely green if nobody could open the figure, or if the refused readers had
// no right to the report: all of them have it, except the clerk.
func TestRecordsOpenOnlyForThePeopleOfTheChat(t *testing.T) {
	s := newSharedAnswer(t)
	for _, reader := range []user.User{s.owner, s.member} {
		got, err := s.open(s.as(reader))
		require.NoError(t, err)
		require.Equal(t, recordsOK, got.Status)
		require.Equal(t, 1, got.Count)
		require.Equal(t, map[string][]string{"number": {"/policies/id-1"}}, got.RecordURLs)
	}
	s.executor.calls = 0

	for name, reader := range map[string]user.User{"a stranger to the chat": s.outside, "a removed member": s.left} {
		_, err := s.open(s.as(reader))
		require.Equal(t, serrors.PermissionDenied, serrors.CodeOf(err), name)
	}
	// Another tenant, under the very id of the owner.
	_, err := s.open(composables.WithTenantID(s.as(s.owner), uuid.New()))
	require.Equal(t, serrors.NotFound, serrors.CodeOf(err))

	got, err := s.open(s.as(s.clerk))
	require.NoError(t, err)
	require.Equal(t, ArtifactRecordsResult{Status: recordsForbidden}, got, "a member without the right to the report learns nothing but the refusal")
	require.Zero(t, s.executor.calls, "a refused reader never reaches the data")
}

// An archived chat is still read by its people, and still by nobody else.
//
// Falsely green if the chat were not archived in the database.
func TestRecordsOfAnArchivedChatKeepTheirReaders(t *testing.T) {
	s := newSharedAnswer(t)
	archived, err := s.session.Archive(time.Now())
	require.NoError(t, err)
	require.NoError(t, s.repo.UpdateSession(s.env.Ctx, archived))
	stored, err := s.repo.GetSession(s.env.Ctx, s.session.ID())
	require.NoError(t, err)
	require.Equal(t, domain.SessionStatusArchived, stored.Status())

	got, err := s.open(s.as(s.member))
	require.NoError(t, err)
	require.Equal(t, recordsOK, got.Status)
	_, err = s.open(s.as(s.outside))
	require.Equal(t, serrors.PermissionDenied, serrors.CodeOf(err))
}

// Two people read the same stored table, each with the links of their own.
//
// Falsely green if the links were stored with the table: the clerk reads after
// the owner and would get the owner's.
func TestAnswerTablesCarryTheLinksOfTheirReader(t *testing.T) {
	s := newSharedAnswer(t)
	read := func(reader user.User) map[string]any {
		out, err := s.call(s.as(reader), "bichat.session.artifacts", SessionArtifactsParams{SessionID: s.session.ID().String()})
		require.NoError(t, err)
		artifacts := out.(SessionArtifactsResult).Artifacts
		require.Len(t, artifacts, 1)
		return artifacts[0].Metadata
	}
	owner := read(s.owner)
	require.Equal(t, records.URLs{"policies": {"/policies/1"}}, owner[records.MetadataURLs])
	require.Equal(t, []string{"policies"}, owner[reporttools.MetadataFigures])

	clerk := read(s.clerk)
	require.NotContains(t, clerk, reporttools.MetadataFigures)
	require.Equal(t, records.URLs{"policies": {""}}, clerk[records.MetadataURLs])
	require.Equal(t, owner["rows"], clerk["rows"], "the answer itself is the same")

	_, err := s.call(s.as(s.outside), "bichat.session.artifacts", SessionArtifactsParams{SessionID: s.session.ID().String()})
	require.Equal(t, serrors.PermissionDenied, serrors.CodeOf(err))
}

// pgReport runs the statements of the report on the database of the test.
type pgReport struct{ env *itf.TestEnvironment }

func (e pgReport) ExecuteQuery(_ context.Context, query string, args []any, _ time.Duration) (*bichatsql.QueryResult, error) {
	rows, err := e.env.Tx.Query(e.env.Ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &bichatsql.QueryResult{}
	for _, field := range rows.FieldDescriptions() {
		out.Columns = append(out.Columns, field.Name)
		out.ColumnTypes = append(out.ColumnTypes, bichatsql.PgOIDToColumnType(field.DataTypeOID))
	}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		for i := range values {
			values[i] = bichatsql.FormatValue(values[i])
		}
		out.Rows = append(out.Rows, values)
	}
	out.RowCount = len(out.Rows)
	return out, rows.Err()
}

// A report grouped by an unbucketed moment opens every record of the moment,
// although the stored answer has no fractions of a second, and the filter of
// the plan holds for the records too.
//
// Falsely green without the two records of one second, or if the source had
// whole seconds only: an exact comparison finds those.
func TestRecordsOfAMomentAreFoundByItsSecond(t *testing.T) {
	env := itf.Setup(t, itf.WithComponents(modules.Components()...))
	catalog, err := reporting.NewCatalog(reporting.Dataset{ID: "moments", Version: "v1", Grain: "a payment", Population: "all", DateBasis: "paid", Timezone: "Asia/Tashkent", PeriodParameterType: "date",
		SourceSQL: `SELECT * FROM (VALUES
			('P-1', 'a', TIMESTAMP '2026-02-01 10:00:00.125'), ('P-2', 'a', TIMESTAMP '2026-02-01 10:00:00.75'),
			('P-3', 'a', TIMESTAMP '2026-02-01 10:00:01'), ('P-4', 'b', TIMESTAMP '2026-02-01 10:00:00.5')
		) AS payments(number, branch, paid) WHERE paid >= $1::date AND paid < $2::date`,
		Dimensions: []reporting.Field{{Name: "number", Type: "string"}, {Name: "branch", Type: "string"}, {Name: "paid", Type: "date"}},
		Measures:   []reporting.Measure{{Field: reporting.Field{Name: "payments", Type: "number"}, Aggregation: "count", Unit: "records"}},
		Records:    reporting.RecordView{Columns: []string{"number"}},
	})
	require.NoError(t, err)
	executor := pgReport{env}
	out, err := reporttools.NewSemanticReportTool(catalog, executor, t.TempDir(), "/exports").CallStructured(env.Ctx, `{"title":"Payments","dataset":"moments","version":"v1","mode":"aggregate","measures":["payments"],"dimensions":[{"name":"paid"}],"filters":[{"field":"branch","operator":"eq","values":["a"]}],"order":[{"field":"paid"}],"period":{"start":"2026-01-01","end_exclusive":"2026-07-01"}}`)
	require.NoError(t, err)
	encoded, err := json.Marshal(out.Artifacts[1].Metadata)
	require.NoError(t, err)
	var stored map[string]any
	require.NoError(t, json.Unmarshal(encoded, &stored))
	require.Len(t, stored["rows"], 2, "one group for a second")

	reports := reporttools.NewReportRecords(catalog, executor, func(context.Context, string) error { return nil }, nil)
	for row, numbers := range [][][]any{{{"P-1"}, {"P-2"}}, {{"P-3"}}} {
		set, err := reports.Open(env.Ctx, stored, row, "payments")
		require.NoError(t, err)
		require.True(t, set.Matches)
		require.Equal(t, numbers, set.Rows)
	}
}
