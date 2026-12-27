package controllers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/antchfx/htmlquery"

	"github.com/iota-uz/iota-sdk/modules"
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/domain/entities/permission"
	"github.com/iota-uz/iota-sdk/modules/core/domain/value_objects/internet"
	"github.com/iota-uz/iota-sdk/modules/logging/domain/aggregates/businessevent"
	"github.com/iota-uz/iota-sdk/modules/logging/history"
	"github.com/iota-uz/iota-sdk/modules/logging/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/logging/permissions"
	"github.com/iota-uz/iota-sdk/modules/logging/presentation/controllers"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/fielddiff"
	"github.com/iota-uz/iota-sdk/pkg/filterq"
	"github.com/iota-uz/iota-sdk/pkg/itf"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	if err := os.Chdir("../../../../"); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func newHistorySuite(t *testing.T, perms ...permission.Permission) *itf.Suite {
	t.Helper()
	suite := itf.NewSuiteBuilder(t).WithComponents(modules.Components()...).AsUser(perms...).Build()
	env := suite.Env()
	registry := itf.GetService[history.Registry](env)
	service := itf.GetService[history.Service](env)
	require.NotNil(t, registry)
	require.NotNil(t, service)
	require.NoError(t, registry.Register(history.Definition{
		Type:           "finance.payment.purpose_changed",
		Version:        1,
		Category:       businessevent.CategoryBusiness,
		TitleKey:       "Payments.History.PurposeChanged",
		DescriptionKey: "Payments.History.PurposeChangedSummary",
		Resources: []history.Resource{{Name: "payment", Fields: []history.Field{
			{Name: "purpose", LabelKey: "Payments.Fields.Purpose", Type: history.ValueString},
		}}},
	}))
	recordPurposeChange(t, suite, "104", "demo_op_104", time.Time{})
	suite.Register(controllers.NewHistoryController("", service, registry))
	return suite
}

// recordPurposeChange stores a payment purpose change by the test actor; a zero at means now.
func recordPurposeChange(t *testing.T, suite *itf.Suite, id, operation string, at time.Time) {
	t.Helper()
	env := suite.Env()
	registry := itf.GetService[history.Registry](env)
	email, err := internet.NewEmail("history-ui-actor@example.com")
	require.NoError(t, err)
	actor := user.New("Anna", "Primerova", email, user.UILanguageEN, user.WithID(42))
	ctx := history.WithExecution(composables.WithUser(env.Ctx, actor), history.Execution{Channel: businessevent.ChannelMCP, OperationID: operation})
	_, err = history.NewWriter(registry, persistence.NewBusinessEventRepository()).Record(ctx, history.Input{
		Type: "finance.payment.purpose_changed", Version: 1, Outcome: businessevent.OutcomeSucceeded, OccurredAt: at,
		Subjects: []businessevent.Subject{{Resource: "payment", ID: id}},
		Changes: []businessevent.Change{{Resource: "payment", ID: id, Fields: []fielddiff.Diff{
			{Field: "purpose", Before: fielddiff.Present(json.RawMessage(`"Service payment"`)), After: fielddiff.Present(json.RawMessage(`"Service payment for September"`))},
		}}},
	})
	require.NoError(t, err)
}

func TestHistoryController_RendersScopeAndChips(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)

	html := suite.GET("/admin/history?resource=payment&id=104&fb=1&f=channel:is:mcp&f=period:after:2026-09-01").Expect(t).Status(http.StatusOK).HTML()
	require.Equal(t, "payment #104", html.Element(`//h1`).Text())
	require.Equal(t, "104", html.Element(`//input[@name="id"]`).Attr("value"))
	require.Equal(t, "payment", html.Element(`//input[@name="resource"]`).Attr("value"))
	require.Equal(t, "channel:is:mcp", html.Element(`//input[@name="f"][@data-fb-chip="0"]`).Attr("value"))
	require.Equal(t, "period:after:2026-09-01", html.Element(`//input[@name="f"][@data-fb-chip="1"]`).Attr("value"))
	require.Equal(t, "1", html.Element(`//input[@name="fb"]`).Attr("value"))
	require.Contains(t, html.Element(`//div[@id="history-events"]`).Attr("hx-get"), "/admin/history/events?resource=payment&id=104&fb=1&f=channel:is:mcp")
	html.Element(`//select[@name="channel"]`).NotExists()
	html.Element(`//form[@action="/admin/history"]//button[@type="submit"]`).NotExists()
	require.Empty(t, html.Elements(`//*[@data-fb-label="Resource"]`), "an object page is pinned to its resource")

	suite.GET("/admin/history/events?resource=payment&id=104&fb=1&f=channel:is:mcp").Expect(t).Status(http.StatusOK).
		Contains(`data-state="ready"`).
		Contains("Primerova Anna").
		Contains("Service payment for September").
		Contains("demo_op_104")

	suite.GET("/admin/history/events?resource=payment&id=105").Expect(t).Status(http.StatusOK).Contains(`data-state="empty"`)
	suite.GET("/admin/history/events?resource=users").Expect(t).Status(http.StatusOK).Contains(`data-state="invalid"`)
	suite.GET("/admin/history/events?fb=1&f=resource:is:users").Expect(t).Status(http.StatusOK).Contains(`data-state="invalid"`)
}

func TestHistoryController_ListsFiltersWithTranslatedLabels(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)

	html := suite.GET("/admin/history?fb=1&f=resource:is:finance.expense,finance.payment").Expect(t).Status(http.StatusOK).HTML()
	for _, field := range []string{"Performed by", "Period", "Resource", "Action", "Channel", "Result"} {
		require.NotEmpty(t, html.Elements(`//*[@data-fb-label="`+field+`"]`), field)
	}
	require.Equal(t, "resource:is:finance.expense,finance.payment", html.Element(`//input[@name="f"][@data-fb-chip="0"]`).Attr("value"))
	require.Contains(t, html.Element(`//input[@name="f"][@data-fb-chip="0"]/following-sibling::div`).Text(), "Expenses, Payments")

	resources := html.Elements(`//option[starts-with(@value, "core.") or starts-with(@value, "finance.")][string-length(@value) - string-length(translate(@value, ".", "")) = 1]`)
	require.NotEmpty(t, resources)
	for _, option := range resources {
		label := strings.TrimSpace(htmlquery.InnerText(option))
		require.NotContains(t, label, ".", "%s is listed by its raw key", htmlquery.SelectAttr(option, "value"))
	}
	groups := html.Elements(`//option[@data-fb-header]`)
	require.NotEmpty(t, groups, "actions are grouped by resource")
	require.Equal(t, "Departments", strings.TrimSpace(htmlquery.InnerText(html.Elements(`//option[@value="__group:Departments"]`)[0])))
}

func TestHistoryController_LegacyResourceLinkBecomesAChip(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)

	html := suite.GET("/admin/history?resource=payment").Expect(t).Status(http.StatusOK).HTML()
	require.Equal(t, "resource:is:payment", html.Element(`//input[@name="f"][@data-fb-chip="0"]`).Attr("value"))
	suite.GET("/admin/history/events?resource=payment").Expect(t).Status(http.StatusOK).Contains(`data-state="ready"`)
	suite.GET("/admin/history/events?resource=payment&resource=ignored&fb=1&f=resource:is:payment,payment").Expect(t).Status(http.StatusOK).Contains(`data-state="ready"`)
}

func TestHistoryController_ShowsTimeInTheApplicationZone(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	tashkent, err := time.LoadLocation("Asia/Tashkent")
	require.NoError(t, err)
	suite.BeforeEach(func(ctx context.Context) context.Context { return composables.WithLocation(ctx, tashkent) })

	page := suite.GET("/admin/history/events?resource=payment&id=104").Expect(t).Status(http.StatusOK).HTML()
	shown := strings.TrimSpace(page.Element(`//time`).Text())
	datetime := page.Element(`//time`).Attr("datetime")
	occurred, err := time.Parse(time.RFC3339, datetime)
	require.NoError(t, err)
	require.Equal(t, occurred.In(tashkent).Format("15:04"), shown)
	require.Equal(t, occurred.In(tashkent).Format("2006-01-02 15:04"), page.Element(`//time`).Attr("title"))
	require.Equal(t, occurred.In(tashkent).Format(time.DateOnly), page.Element(`//h2[@data-day]`).Attr("data-day"))
}

func TestHistoryController_FiltersByPeriodInTheApplicationZone(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	tashkent, err := time.LoadLocation("Asia/Tashkent")
	require.NoError(t, err)
	suite.BeforeEach(func(ctx context.Context) context.Context { return composables.WithLocation(ctx, tashkent) })

	// 2026-10-01T20:00Z is already October 2 in Tashkent (UTC+5) but still October 1 in UTC.
	recordPurposeChange(t, suite, "201", "op_201", time.Date(2026, 10, 1, 18, 59, 0, 0, time.UTC))
	recordPurposeChange(t, suite, "202", "op_202", time.Date(2026, 10, 1, 20, 0, 0, 0, time.UTC))
	recordPurposeChange(t, suite, "203", "op_203", time.Date(2026, 10, 2, 18, 59, 0, 0, time.UTC))
	recordPurposeChange(t, suite, "204", "op_204", time.Date(2026, 10, 2, 19, 0, 0, 0, time.UTC))

	suite.GET("/admin/history/events?fb=1&f=period:on:2026-10-02").Expect(t).Status(http.StatusOK).
		Contains(`data-state="ready"`).
		Contains("payment #202").
		Contains("payment #203").
		NotContains("payment #201").
		NotContains("payment #204").
		NotContains("payment #104")
	suite.GET("/admin/history/events?fb=1&f=period:between:2026-10-01,2026-10-01").Expect(t).Status(http.StatusOK).
		Contains("payment #201").
		NotContains("payment #202")
	suite.GET("/admin/history/events?fb=1&f=period:before:2000-01-01").Expect(t).Status(http.StatusOK).Contains(`data-state="empty"`)
}

// Without an application time zone the timeline reads UTC days, so the chip must show UTC dates
// even on a server in another zone. It changes time.Local, so it does not run in parallel.
func TestHistoryController_ChipShowsTheQueriedDays(t *testing.T) {
	suite := newHistorySuite(t, permissions.ViewLogs)
	local := time.Local
	t.Cleanup(func() { time.Local = local })

	today := func() string { return time.Now().UTC().Format(filterq.DateLayout) }
	// Fourteen hours ahead and eleven behind: at least one is on another day than UTC.
	for _, offset := range []int{14, -11} {
		time.Local = time.FixedZone("server", offset*3600)
		before := today()
		page := suite.GET("/admin/history?fb=1&f=period:between:preset:last_30d").Expect(t).Status(http.StatusOK).Body()
		require.Regexp(t, `&#34;today&#34;:&#34;(`+before+`|`+today()+`)&#34;`, page)
	}
}

func TestHistoryController_DaysAndTimesShareUTCWithoutAnApplicationZone(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	recordPurposeChange(t, suite, "205", "op_205", time.Date(2026, 10, 1, 20, 0, 0, 0, time.UTC))

	page := suite.GET("/admin/history/events?resource=payment&id=205").Expect(t).Status(http.StatusOK).HTML()
	require.Equal(t, "2026-10-01", page.Element(`//h2[@data-day]`).Attr("data-day"))
	require.Equal(t, "20:00", strings.TrimSpace(page.Element(`//time`).Text()))
	require.Equal(t, "2026-10-01 20:00", page.Element(`//time`).Attr("title"))
}

func TestHistoryController_DeniesWithoutPermission(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t)

	suite.GET("/admin/history").Expect(t).Status(http.StatusForbidden)
	suite.GET("/admin/history/events").Expect(t).Status(http.StatusOK).
		Contains(`data-state="denied"`).
		NotContains("Service payment for September")
}

func TestHistoryController_ShowsTranslatedValuesAndObjectCaptions(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	env := suite.Env()
	registry := itf.GetService[history.Registry](env)
	require.NoError(t, registry.Register(history.Definition{
		Type: "hrm.contract.status_changed", Version: 1, Category: businessevent.CategoryBusiness,
		TitleKey: "Contracts.History.StatusChanged", DescriptionKey: "Contracts.History.StatusChangedSummary",
		Resources: []history.Resource{{
			Name: "contract",
			Labels: func(_ context.Context, ids []string) (map[string]string, error) {
				return map[string]string{"7": "Contract A-7"}, nil
			},
			Fields: []history.Field{{Name: "status", LabelKey: "Contracts.Fields.Status", Type: history.ValueString, ValueKeyPrefix: "Debts.Statuses"}},
		}},
	}))
	email, err := internet.NewEmail("history-ui-captions@example.com")
	require.NoError(t, err)
	actor := user.New("Anna", "Primerova", email, user.UILanguageEN, user.WithID(42))
	ctx := history.WithExecution(composables.WithUser(env.Ctx, actor), history.Execution{Channel: businessevent.ChannelUI, OperationID: "op_contract_7"})
	_, err = history.NewWriter(registry, persistence.NewBusinessEventRepository()).Record(ctx, history.Input{
		Type: "hrm.contract.status_changed", Version: 1, Outcome: businessevent.OutcomeSucceeded,
		Subjects: []businessevent.Subject{{Resource: "contract", ID: "7"}},
		Changes: []businessevent.Change{{Resource: "contract", ID: "7", Fields: []fielddiff.Diff{
			{Field: "status", Before: fielddiff.Present(json.RawMessage(`"PENDING"`)), After: fielddiff.Present(json.RawMessage(`"ON_HOLD"`))},
		}}},
	})
	require.NoError(t, err)

	page := suite.GET("/admin/history/events?resource=contract&id=7").Expect(t).Status(http.StatusOK).HTML()
	translated := page.Element(`//span[@data-code="PENDING"]`)
	require.Equal(t, "Pending", translated.Text())
	require.Equal(t, "PENDING", translated.Attr("title"), "the stored code stays in the tooltip")
	require.Contains(t, page.Element(`//details`).Text(), "ON_HOLD", "an unknown code is shown as stored")
	require.Contains(t, page.Element(`//details`).Text(), "contract: Contract A-7")

	html := suite.GET("/admin/history?resource=contract&id=7").Expect(t).Status(http.StatusOK).HTML()
	require.Equal(t, "contract: Contract A-7", html.Element(`//h1`).Text())
}

// recordAs stores a payment purpose change through a channel, by the named user.
func recordAs(t *testing.T, suite *itf.Suite, id string, channel businessevent.Channel, userID uint, firstName string) {
	t.Helper()
	env := suite.Env()
	email, err := internet.NewEmail("history-ui-" + strings.ToLower(firstName) + "@example.com")
	require.NoError(t, err)
	ctx := history.WithExecution(
		composables.WithUser(env.Ctx, user.New(firstName, "Primerov", email, user.UILanguageEN, user.WithID(userID))),
		history.Execution{Channel: channel, OperationID: "op_" + id},
	)
	_, err = history.NewWriter(itf.GetService[history.Registry](env), persistence.NewBusinessEventRepository()).Record(ctx, history.Input{
		Type: "finance.payment.purpose_changed", Version: 1, Outcome: businessevent.OutcomeSucceeded,
		Subjects: []businessevent.Subject{{Resource: "payment", ID: id}},
		Changes: []businessevent.Change{{Resource: "payment", ID: id, Fields: []fielddiff.Diff{
			{Field: "purpose", Before: fielddiff.Present(json.RawMessage(`"Old"`)), After: fielddiff.Present(json.RawMessage(`"New"`))},
		}}},
	})
	require.NoError(t, err)
}

func TestHistoryController_TabsSplitPeopleFromMachines(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	recordAs(t, suite, "301", businessevent.ChannelUI, 301, "Boris")
	recordAs(t, suite, "302", businessevent.ChannelAPI, 302, "Clara")
	recordAs(t, suite, "303", businessevent.ChannelJob, 303, "Dmitry")

	shows := func(query string, present, absent []string) {
		t.Helper()
		response := suite.GET("/admin/history/events" + query).Expect(t).Status(http.StatusOK).Contains(`data-state="ready"`)
		for _, id := range present {
			response.Contains("payment #" + id)
		}
		for _, id := range absent {
			response.NotContains("payment #" + id)
		}
	}
	shows("", []string{"301", "104"}, []string{"302", "303"})
	shows("?tab=api", []string{"302"}, []string{"301", "303"})
	shows("?tab=auto", []string{"303"}, []string{"301", "302"})
	shows("?tab=all", []string{"301", "302", "303"}, nil)
	// A link made before the tabs names its channel, which decides alone.
	shows("?fb=1&f=channel:is:job", []string{"303"}, []string{"301", "302"})
	// One object and one actor are shown whole, wherever the events came from.
	shows("?resource=payment&id=302", []string{"302"}, []string{"301"})
	shows("?actor=303&actor_name=Dmitry", []string{"303"}, []string{"301"})
	shows("?fb=1&f=actor:is:302", []string{"302"}, []string{"301", "104"})
	shows("?tab=people&fb=1&f=actor:is:301,302", []string{"301"}, []string{"302"})
	shows("?tab=all&fb=1&f=actor:is:301,302", []string{"301", "302"}, []string{"303", "104"})

	html := suite.GET("/admin/history?fb=1&f=channel:is:job&f=period:after:2026-01-01").Expect(t).Status(http.StatusOK).HTML()
	people := html.Element(`//a[contains(@href, "tab=people")]`).Attr("href")
	require.NotContains(t, people, "channel", "a tab decides the channel itself")
	require.Contains(t, people, "period")
	require.NotEmpty(t, html.Elements(`//*[@value="301"]`), "people are offered as a filter")
	require.Empty(t, html.Elements(`//*[@value="302"]`), "a caller of the API is not an employee to pick")
}

func TestHistoryController_FindsAnObjectByNameAndLinksToIt(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	registry := itf.GetService[history.Registry](suite.Env())
	require.NoError(t, registry.Register(history.Definition{
		Type: "finance.payment.checked", Version: 1, Category: businessevent.CategoryBusiness,
		TitleKey: "Payments.History.Checked", DescriptionKey: "Payments.History.CheckedSummary",
		Resources: []history.Resource{{
			Name: "payment",
			URLs: func(context.Context, []string) (map[string]string, error) {
				return map[string]string{"302": "/finance/payments/302"}, nil
			},
			Search: func(_ context.Context, query string) ([]string, error) {
				if strings.Contains("PAY-0302", query) {
					return []string{"302"}, nil
				}
				return nil, nil
			},
		}},
	}))
	recordAs(t, suite, "302", businessevent.ChannelAPI, 302, "Clara")

	page := suite.GET("/admin/history/events?q=0302").Expect(t).Status(http.StatusOK).
		Contains("payment #302").
		NotContains("payment #104").HTML()
	require.Equal(t, "payment #302", strings.TrimSpace(page.Element(`//summary//a[@href="/finance/payments/302"]`).Text()))
	suite.GET("/admin/history/events?q=nothing").Expect(t).Status(http.StatusOK).Contains(`data-state="empty"`)
	require.Equal(t, "0302", suite.GET("/admin/history?q=0302").Expect(t).Status(http.StatusOK).HTML().Element(`//input[@name="q"]`).Attr("value"))
}

func TestHistoryController_AppendsTheNextPageUnderTheSameDay(t *testing.T) {
	t.Parallel()
	suite := newHistorySuite(t, permissions.ViewLogs)
	day := time.Date(2026, 3, 5, 8, 0, 0, 0, time.UTC)
	for i := range history.DefaultLimit + 1 {
		recordPurposeChange(t, suite, "9"+strconv.Itoa(i), "op_page_"+strconv.Itoa(i), day.Add(time.Duration(i)*time.Minute))
	}

	first := suite.GET("/admin/history/events?fb=1&f=period:on:2026-03-05").Expect(t).Status(http.StatusOK).HTML()
	require.Len(t, first.Elements(`//h2[@data-day="2026-03-05"]`), 1)
	next := first.Element(`//*[@data-history-more]`).Attr("hx-get")
	require.Contains(t, next, "/admin/history/events?")

	second := suite.GET(next).Expect(t).Status(http.StatusOK).Contains("payment #90<").HTML()
	require.Empty(t, second.Elements(`//h2[@data-day]`), "the day's heading is already on screen")
	require.Empty(t, second.Elements(`//*[@data-history-more]`))
}
