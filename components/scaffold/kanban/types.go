package kanban

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"

	"github.com/a-h/templ"
	"github.com/iota-uz/iota-sdk/pkg/composables"
)

// Config configures a board. When ColumnChangeURL or CardChangeURL answers with
// an error, the moved item returns to its place and a toast shows the reason:
// answer a refused move with a 4xx status and a plain text message.
type Config[C Card] struct {
	ColumnChangeURL string
	CardChangeURL   string
	CardLoadURL     string
	ColumnLoads     map[string]*ColumnLoadState
	Board           Board[C]
	// BeforeCardChange is an optional JavaScript expression evaluating to a
	// function invoked before a card change is committed. It receives
	// { cardKey, oldCol, newCol, oldIndex, newIndex } and may return a plain
	// value or a promise; returning exactly false cancels the move, reverts
	// the card to its original position and skips the HTMX card change post,
	// without a message: the function has already told the user. Throwing or
	// rejecting reverts the card and shows an error toast, with the reason when
	// it is a string.
	BeforeCardChange string
}

func NewConfig[C Card](board Board[C], columnChangeURL, cardChangeURL string) *Config[C] {
	return &Config[C]{
		Board:           board,
		ColumnChangeURL: columnChangeURL,
		CardChangeURL:   cardChangeURL,
		ColumnLoads:     make(map[string]*ColumnLoadState),
	}
}

const (
	QueryParamColumn       = "kanbanColumn"
	LegacyQueryParamColumn = "colKey"
)

const (
	queryParamPage  = "page"
	queryParamLimit = "limit"
)

const (
	FormParamColumnKey      = "colKey"
	FormParamColumnOldIndex = "colOldIndex"
	FormParamColumnNewIndex = "colNewIndex"
	FormParamCardKey        = "cardKey"
	FormParamCardOldColumn  = "cardOldCol"
	FormParamCardNewColumn  = "cardNewCol"
	FormParamCardOldIndex   = "cardOldIndex"
	FormParamCardNewIndex   = "cardNewIndex"
)

var transportQueryParams = []string{
	QueryParamColumn,
	LegacyQueryParamColumn,
	queryParamPage,
	queryParamLimit,
	FormParamColumnOldIndex,
	FormParamColumnNewIndex,
	FormParamCardKey,
	FormParamCardOldColumn,
	FormParamCardNewColumn,
	FormParamCardOldIndex,
	FormParamCardNewIndex,
}

type ColumnLoadState struct {
	NextPage int
	PerPage  int
}

func (c *Config[C]) WithCardLoadURL(url string) *Config[C] {
	c.CardLoadURL = url
	return c
}

func (c *Config[C]) WithBeforeCardChange(expr string) *Config[C] {
	c.BeforeCardChange = expr
	return c
}

func (c *Config[C]) WithColumnLoad(columnKey string, state *ColumnLoadState) *Config[C] {
	if c.ColumnLoads == nil {
		c.ColumnLoads = make(map[string]*ColumnLoadState)
	}

	if state == nil || state.NextPage < 1 || state.PerPage < 1 {
		delete(c.ColumnLoads, columnKey)
		return c
	}

	c.ColumnLoads[columnKey] = state
	return c
}

func (c *Config[C]) WithColumnLoads(loads map[string]*ColumnLoadState) *Config[C] {
	if c.ColumnLoads == nil {
		c.ColumnLoads = make(map[string]*ColumnLoadState, len(loads))
	}

	for key, state := range loads {
		c.WithColumnLoad(key, state)
	}

	return c
}

func (c *Config[C]) ColumnLoad(columnKey string) *ColumnLoadState {
	if c == nil || c.ColumnLoads == nil {
		return nil
	}

	state, ok := c.ColumnLoads[columnKey]
	if !ok || state == nil || state.NextPage < 1 || state.PerPage < 1 {
		return nil
	}

	return state
}

func CurrentQueryParams(ctx context.Context) url.Values {
	params, _ := composables.UseParams(ctx)
	currentParams := url.Values{}
	if params != nil && params.Request != nil {
		currentParams = CleanQueryParams(params.Request.URL.Query())
	}

	return currentParams
}

func ColumnKey(values url.Values) string {
	if colKey := values.Get(QueryParamColumn); colKey != "" {
		return colKey
	}

	return values.Get(LegacyQueryParamColumn)
}

func CleanQueryParams(values url.Values) url.Values {
	params := url.Values{}
	for key, vals := range values {
		for _, value := range vals {
			params.Add(key, value)
		}
	}

	for _, key := range transportQueryParams {
		params.Del(key)
	}

	return params
}

func ColumnCardsTargetID(columnKey string) string {
	return "kanban-column-cards-" + columnKey
}

func ColumnSpinnerID(columnKey string) string {
	return "kanban-column-spinner-" + columnKey
}

func ColumnTriggerID(boardKey string) string {
	return "kanban-column-trigger-" + boardKey
}

func CardTriggerID(boardKey string) string {
	return "kanban-card-trigger-" + boardKey
}

func ColumnTriggerFormID(boardKey string) string {
	return "kanban-column-trigger-form-" + boardKey
}

func CardTriggerFormID(boardKey string) string {
	return "kanban-card-trigger-form-" + boardKey
}

func nextColumnChunkURL(baseURL, columnKey string, state *ColumnLoadState, currentParams url.Values) string {
	if state == nil {
		return baseURL
	}

	params := CleanQueryParams(currentParams)

	params.Set(QueryParamColumn, columnKey)
	params.Set(queryParamPage, strconv.Itoa(state.NextPage))
	params.Set(queryParamLimit, strconv.Itoa(state.PerPage))

	return baseURL + "?" + params.Encode()
}

func columnSortConfig(triggerID string) string {
	return fmt.Sprintf(`{
		delayOnTouchOnly: true,
		delay: 150,
		touchStartThreshold: 8,
		onStart: (event) => grab(event),
		onEnd: (event) => {
			const undo = drop(event);
			if (event.from === event.to && event.oldIndex === event.newIndex) return;
			changeCol({
				key: event.item.dataset.colKey,
				oldIndex: event.oldIndex,
				newIndex: event.newIndex
			});
			commit(%q, 'columnChanged', undo);
		}
	}`, "#"+triggerID)
}

func cardSortConfig(triggerID, beforeCardChange string) string {
	if beforeCardChange == "" {
		return fmt.Sprintf(`{
		delayOnTouchOnly: true,
		delay: 150,
		touchStartThreshold: 8,
		onStart: (event) => grab(event),
		onEnd: (event) => {
			const undo = drop(event);
			if (event.from === event.to && event.oldIndex === event.newIndex) return;
			changeCard({
				key: event.item.dataset.cardKey,
				newCol: event.to.dataset.colKey,
				oldCol: event.from.dataset.colKey,
				oldIndex: event.oldIndex,
				newIndex: event.newIndex
			});
			commit(%q, 'cardChanged', undo);
		}
	}`, "#"+triggerID)
	}

	return fmt.Sprintf(`{
		delayOnTouchOnly: true,
		delay: 150,
		touchStartThreshold: 8,
		onStart: (event) => grab(event),
		onEnd: (event) => {
			const undo = drop(event);
			if (event.from === event.to && event.oldIndex === event.newIndex) return;
			const ctx = {
				cardKey: event.item.dataset.cardKey,
				newCol: event.to.dataset.colKey,
				oldCol: event.from.dataset.colKey,
				oldIndex: event.oldIndex,
				newIndex: event.newIndex
			};
			const settle = (allowed) => {
				if (allowed === false) return undo();
				changeCard({ ...ctx, key: ctx.cardKey });
				commit(%q, 'cardChanged', undo);
			};
			try {
				const decision = (%s)(ctx);
				if (decision && typeof decision.then === 'function') {
					decision.then(settle, (reason) => checkFailed(undo, reason));
				} else {
					settle(decision);
				}
			} catch (reason) {
				checkFailed(undo, reason);
			}
		}
	}`, "#"+triggerID, beforeCardChange)
}

type Card interface {
	Key() string
	Component() templ.Component
}

type Column[C Card] interface {
	Key() string
	Title() templ.Component
	Cards() []C
}

type Board[C Card] interface {
	Key() string
	Title() string
	Columns() []Column[C]
}

type boardImpl[T Card] struct {
	key     string
	title   string
	columns []Column[T]
}

func (b *boardImpl[T]) Columns() []Column[T] {
	return b.columns
}

func (b *boardImpl[T]) Key() string {
	return b.key
}

func (b *boardImpl[T]) Title() string {
	return b.title
}

func NewBoard[T Card](key, title string, cols ...Column[T]) Board[T] {
	return &boardImpl[T]{
		key:     key,
		title:   title,
		columns: cols,
	}
}

type cardImpl struct {
	key       string
	component templ.Component
}

func (c *cardImpl) Component() templ.Component {
	return c.component
}

func (c *cardImpl) Key() string {
	return c.key
}

func NewCard(key string, component templ.Component) Card {
	return &cardImpl{key: key, component: component}
}

type columnImpl[T Card] struct {
	key   string
	title templ.Component
	cards []T
}

func (c *columnImpl[T]) Key() string {
	return c.key
}
func (c *columnImpl[T]) Title() templ.Component {
	return c.title
}

func (c *columnImpl[T]) Cards() []T {
	return c.cards
}

func (c *columnImpl[T]) AddCard(position int, card T) {
	c.cards = slices.Insert(c.cards, position, card)
}

func NewColumn[T Card](key string, title templ.Component, cards ...T) Column[T] {
	return &columnImpl[T]{
		key:   key,
		title: title,
		cards: cards,
	}
}
