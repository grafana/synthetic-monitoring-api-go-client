package smapi

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"time"
)

const (
	// defaultPageSize is sent when the caller does not set WithPageSize.
	// The API only returns the paginated envelope when page_size is present,
	// so the page methods must always send one.
	defaultPageSize = 50

	// paramPageSize is the query parameter that opts into pagination.
	paramPageSize = "page_size"

	// maxCheckLabelFilters is the number of label filters the API accepts
	// on one request; more is rejected with a 400.
	maxCheckLabelFilters = 10
)

// ErrInvalidListOptions is returned, wrapped with detail, when the options
// passed to a list call cannot be sent to the API, either because the API
// would reject them or because it would silently ignore them. No request is
// made in that case.
var ErrInvalidListOptions = errors.New("invalid list options")

// Page is one page of results from a paginated list endpoint.
//
// Cursors are opaque: pass them back with WithCursor and never parse them. An
// empty cursor means there is no page in that direction.
//
// The API clamps the requested page size to a deployment-specific maximum, so
// len(Items) can be smaller than the size passed to WithPageSize even when
// more pages exist. Use NextCursor, not the length of Items, to detect the last
// page.
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
	PrevCursor string `json:"prev_cursor"`

	// Next and Prev are path-relative URLs mirroring the Link header. They
	// are empty when there is no page in that direction.
	Next string `json:"next,omitempty"`
	Prev string `json:"prev,omitempty"`

	// TotalCount is nil when the endpoint does not report a total, which
	// is distinct from a total of zero.
	TotalCount *int `json:"total_count,omitempty"`
}

// Direction selects which side of a cursor a page is read from.
type Direction string

const (
	// DirectionAfter reads the page following the cursor. This is the
	// default.
	DirectionAfter Direction = "after"

	// DirectionBefore reads the page preceding the cursor. It requires a
	// cursor.
	DirectionBefore Direction = "before"
)

// ListOption configures a paginated list call. The options returned by
// WithPageSize, WithCursor and WithDirection are ListOptions.
type ListOption interface {
	applyList(*listParams)
}

// CheckListOption configures a paginated check list call. Every ListOption is
// also a CheckListOption; WithSearch, WithEnabled, WithMinFrequency,
// WithMaxFrequency and WithLabel apply to checks only.
type CheckListOption interface {
	applyCheckList(*listParams)
}

// PageOption is an option that applies to every paginated list call, checks
// and probes alike. It is both a ListOption and a CheckListOption.
type PageOption interface {
	ListOption
	CheckListOption
}

type listParams struct {
	pageSize  int
	cursor    string
	direction Direction

	search       string
	enabled      *bool
	minFrequency time.Duration
	maxFrequency time.Duration
	labels       []string

	// errs collects option problems so they are reported together, from
	// validate, instead of from inside individual options.
	errs []error
}

// pageOpt is an option valid for any paginated endpoint.
type pageOpt func(*listParams)

func (o pageOpt) applyList(p *listParams)      { o(p) }
func (o pageOpt) applyCheckList(p *listParams) { o(p) }

// checkOpt is an option valid only for the check list endpoint.
type checkOpt func(*listParams)

func (o checkOpt) applyCheckList(p *listParams) { o(p) }

// WithPageSize sets the maximum number of items per page. It must be positive.
// If it is not set, a default is used. The API may return fewer items than
// asked for, see Page.
func WithPageSize(n int) PageOption {
	return pageOpt(func(p *listParams) {
		if n < 1 {
			p.errs = append(p.errs, fmt.Errorf("page size must be positive, got %d", n))

			return
		}

		p.pageSize = n
	})
}

// WithCursor sets the cursor of the page to read, taken from a previous Page.
func WithCursor(cursor string) PageOption {
	return pageOpt(func(p *listParams) { p.cursor = cursor })
}

// WithDirection sets which side of the cursor to read. DirectionBefore
// requires WithCursor.
func WithDirection(d Direction) PageOption {
	return pageOpt(func(p *listParams) {
		switch d {
		case DirectionAfter, DirectionBefore:
			p.direction = d
		default:
			p.errs = append(p.errs, fmt.Errorf("unknown direction %q", d))
		}
	})
}

// WithSearch restricts checks to those matching the search text.
func WithSearch(search string) CheckListOption {
	return checkOpt(func(p *listParams) { p.search = search })
}

// WithEnabled restricts checks to enabled or disabled ones.
func WithEnabled(enabled bool) CheckListOption {
	return checkOpt(func(p *listParams) { p.enabled = &enabled })
}

// WithMinFrequency restricts checks to those running at least this often
// apart. It must not be negative; zero means no lower bound.
func WithMinFrequency(d time.Duration) CheckListOption {
	return checkOpt(func(p *listParams) {
		if d < 0 {
			p.errs = append(p.errs, fmt.Errorf("minimum frequency must not be negative, got %s", d))

			return
		}

		p.minFrequency = d
	})
}

// WithMaxFrequency restricts checks to those running at most this often
// apart. It must not be negative; zero means no upper bound.
func WithMaxFrequency(d time.Duration) CheckListOption {
	return checkOpt(func(p *listParams) {
		if d < 0 {
			p.errs = append(p.errs, fmt.Errorf("maximum frequency must not be negative, got %s", d))

			return
		}

		p.maxFrequency = d
	})
}

// WithLabel restricts checks to those carrying the label. It can be given
// several times, in which case a check must carry all of them. At most 10
// labels can be used on one call.
func WithLabel(name, value string) CheckListOption {
	return checkOpt(func(p *listParams) {
		if name == "" {
			p.errs = append(p.errs, errors.New("label name must not be empty"))

			return
		}

		p.labels = append(p.labels, name+"="+value)
	})
}

// validate reports problems the API would either reject or silently ignore.
func (p *listParams) validate() error {
	// Copy, so appending below can never write into a slice shared with
	// another walk.
	errs := slices.Clone(p.errs)

	if p.direction == DirectionBefore && p.cursor == "" {
		errs = append(errs, errors.New("direction before requires a cursor"))
	}

	if len(p.labels) > maxCheckLabelFilters {
		errs = append(errs, fmt.Errorf("at most %d label filters are allowed, got %d", maxCheckLabelFilters, len(p.labels)))
	}

	if p.minFrequency > 0 && p.maxFrequency > 0 && p.minFrequency > p.maxFrequency {
		errs = append(errs, fmt.Errorf("minimum frequency %s is greater than maximum frequency %s", p.minFrequency, p.maxFrequency))
	}

	if len(errs) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %w", ErrInvalidListOptions, errors.Join(errs...))
}

// query encodes the parameters. page_size is always present.
func (p *listParams) query() url.Values {
	q := make(url.Values)

	pageSize := p.pageSize
	if pageSize == 0 {
		pageSize = defaultPageSize
	}

	q.Set(paramPageSize, strconv.Itoa(pageSize))

	if p.cursor != "" {
		q.Set("cursor", p.cursor)
	}

	if p.direction != "" {
		q.Set("direction", string(p.direction))
	}

	if p.search != "" {
		q.Set("search", p.search)
	}

	if p.enabled != nil {
		q.Set("enabled", strconv.FormatBool(*p.enabled))
	}

	if p.minFrequency > 0 {
		q.Set("min_frequency", strconv.FormatInt(p.minFrequency.Milliseconds(), 10))
	}

	if p.maxFrequency > 0 {
		q.Set("max_frequency", strconv.FormatInt(p.maxFrequency.Milliseconds(), 10))
	}

	for _, l := range p.labels {
		q.Add("label", l)
	}

	return q
}

func buildListQuery(opts []CheckListOption) (string, error) {
	var p listParams

	for _, o := range opts {
		o.applyCheckList(&p)
	}

	if err := p.validate(); err != nil {
		return "", err
	}

	return p.query().Encode(), nil
}

func buildProbeListQuery(opts []ListOption) (string, error) {
	var p listParams

	for _, o := range opts {
		o.applyList(&p)
	}

	if err := p.validate(); err != nil {
		return "", err
	}

	return p.query().Encode(), nil
}

// ValidateCheckListOptions reports whether opts can be sent to the API, without
// making a request. The list calls perform the same validation and return the
// same error; use this to reject bad input before doing anything with side
// effects, such as authenticating. The error wraps ErrInvalidListOptions.
func ValidateCheckListOptions(opts ...CheckListOption) error {
	_, err := buildListQuery(opts)

	return err
}

// ValidateListOptions is like ValidateCheckListOptions, for the probe and
// token list calls.
func ValidateListOptions(opts ...ListOption) error {
	_, err := buildProbeListQuery(opts)

	return err
}
