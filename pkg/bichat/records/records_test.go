package records

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type fakeResolver struct {
	calls int
	refs  []Ref
	found map[Ref]string
	err   error
}

func (f *fakeResolver) Kinds() []Kind { return []Kind{{Name: "policy"}, {Name: "claim"}} }
func (f *fakeResolver) Resolve(_ context.Context, refs []Ref) (map[Ref]string, error) {
	f.calls++
	f.refs = refs
	return f.found, f.err
}

// False green if every id were found: a missing record must stay plain text
// and must not shift the link of its neighbour.
func TestResolveKeepsLinksOnTheirRows(t *testing.T) {
	t.Parallel()
	resolver := &fakeResolver{found: map[Ref]string{{Kind: "policy", ID: "a"}: "/p/a", {Kind: "claim", ID: "7"}: "/c/7"}}
	got, err := Resolve(context.Background(), resolver, Table{
		Columns: []string{"number", "policy_id", "claim", "claim_id"},
		Rows:    [][]any{{"1", "a", "x", 7.0}, {"2", "gone", "y", nil}, {"3", "a", "z", "7"}},
		Links:   []Column{{Column: "number", IDColumn: "policy_id", Kind: "policy"}, {Column: "claim", IDColumn: "claim_id", Kind: "claim"}},
	})
	require.NoError(t, err)
	require.Equal(t, URLs{"number": {"/p/a", "", "/p/a"}, "claim": {"/c/7", "", "/c/7"}}, got[0])
	require.Equal(t, 1, resolver.calls, "a query per row or per table is not allowed")
	require.Len(t, resolver.refs, 3, "a repeated id is asked for once")
}

// False green if the test only read the returned maps: links of one reader
// written into the stored metadata would leak to the next one.
func TestWithURLsDoesNotTouchStoredMetadata(t *testing.T) {
	t.Parallel()
	resolver := &fakeResolver{found: map[Ref]string{{Kind: "policy", ID: "a"}: "/p/a"}}
	stored := []map[string]any{
		{"columns": []any{"number", "id"}, "rows": []any{[]any{"1", "a"}}, MetadataLinks: []any{map[string]any{"column": "number", "id_column": "id", "kind": "policy"}}},
		{"columns": []any{"old"}, "rows": []any{[]any{"answer"}}},
		nil,
	}
	got, err := WithURLs(context.Background(), resolver, stored)
	require.NoError(t, err)
	require.Equal(t, URLs{"number": {"/p/a"}}, got[0][MetadataURLs])
	require.NotContains(t, stored[0], MetadataURLs)
	require.Equal(t, stored[1], got[1], "an answer saved before links must stay as it was")

	resolver.err = errors.New("down")
	_, err = WithURLs(context.Background(), resolver, stored)
	require.Error(t, err)
}

// False green if only one bad declaration were tried: each message tells the
// model a different correction.
func TestValidateExplainsWhatIsWrong(t *testing.T) {
	t.Parallel()
	kinds := (&fakeResolver{}).Kinds()
	columns := []string{"number", "policy_id"}
	require.NoError(t, Validate(columns, []Column{{Column: "number", IDColumn: "policy_id", Kind: "policy"}}, kinds))
	for want, links := range map[string][]Column{
		"no column":    {{Column: "nope", IDColumn: "policy_id", Kind: "policy"}},
		"no id_column": {{Column: "number", IDColumn: "nope", Kind: "policy"}},
		"unknown kind": {{Column: "number", IDColumn: "policy_id", Kind: "https://evil.example"}},
		"linked twice": {{Column: "number", IDColumn: "policy_id", Kind: "policy"}, {Column: "number", IDColumn: "policy_id", Kind: "claim"}},
		"is hidden":    {{Column: "policy_id", IDColumn: "policy_id", Kind: "policy"}},
	} {
		err := Validate(columns, links, kinds)
		require.ErrorIs(t, err, ErrColumns)
		require.ErrorContains(t, err, want)
	}
}

// False green with a small number only: JSON rounds just the large ones, and a
// rounded identifier belongs to another record.
func TestWithURLsRefusesIdentifiersThatJSONRounds(t *testing.T) {
	t.Parallel()
	resolver := &fakeResolver{found: map[Ref]string{{Kind: "policy", ID: "9007199254740992"}: "/p/other", {Kind: "policy", ID: "9007199254740993"}: "/p/text", {Kind: "policy", ID: "42"}: "/p/42"}}
	got, err := WithURLs(context.Background(), resolver, []map[string]any{{
		"columns": []any{"number", "id"}, "rows": []any{[]any{"1", int64(9007199254740993)}, []any{"2", "9007199254740993"}, []any{"3", int64(42)}},
		MetadataLinks: []any{map[string]any{"column": "number", "id_column": "id", "kind": "policy"}},
	}})
	require.NoError(t, err)
	require.Equal(t, URLs{"number": {"", "/p/text", "/p/42"}}, got[0][MetadataURLs])
}
