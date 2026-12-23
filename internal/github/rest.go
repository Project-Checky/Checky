package github

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"iter"
	"maps"
	"net/http"
	"net/url"
	"strconv"

	"github.com/Project-Checky/Checky/internal/textutil"
)

// get sends one request. The error is a *RateLimitError or an *APIError unless the answer is 200.
func get(ctx context.Context, t Transport, path string, params url.Values) (*Response, error) {
	reply, err := t.Get(ctx, path, params)
	if err != nil {
		return nil, err
	}
	if err := reply.checkLimit(); err != nil {
		return nil, err
	}
	if reply.Status != http.StatusOK {
		return nil, &APIError{Status: reply.Status, Message: reply.message()}
	}
	return reply, nil
}

// pages yields the items of page 1, 2, ... until a page is short. The caller may stop earlier. An error is the last
// thing it yields.
func pages[T any](ctx context.Context, s *source, path string, params url.Values, key string) iter.Seq2[[]T, error] {
	return func(yield func([]T, error) bool) {
		asked := url.Values{"per_page": {strconv.Itoa(s.sizes.page)}}
		maps.Copy(asked, params)
		for page := 1; ; page++ {
			asked.Set("page", strconv.Itoa(page))
			reply, err := get(ctx, s.transport, "repos/"+s.repo+"/"+path, asked)
			if err != nil {
				yield(nil, err)
				return
			}
			items, err := listOf[T](reply, key)
			if err != nil {
				yield(nil, err)
				return
			}
			if !yield(items, nil) || len(items) < s.sizes.page {
				return
			}
			if reply.exhausted() {
				yield(nil, &RateLimitError{"rate limit reached; reset at " + reply.reset()})
				return
			}
		}
	}
}

// listOf reads the items of a page. They are the whole answer, or one member of it.
func listOf[T any](reply *Response, key string) ([]T, error) {
	unexpected := &APIError{Status: reply.Status, Message: "unexpected answer"}
	list := jsontext.Value(bytes.TrimSpace(reply.Body))
	if key != "" && list.Kind() == jsontext.KindBeginObject {
		var members map[string]jsontext.Value
		if json.Unmarshal(list, &members, lenient) != nil {
			return nil, unexpected
		}
		member, stated := members[key]
		if !stated {
			return nil, nil
		}
		list = member
	}
	if list.Kind() != jsontext.KindBeginArray || !list.IsValid(lenient) {
		return nil, unexpected
	}
	var items []T
	if err := json.Unmarshal(list, &items, lenient); err != nil {
		return nil, fmt.Errorf("answer of GitHub: %w", err)
	}
	return items, nil
}

// listed is what every item of a list has.
type listed struct {
	ID        *int64 `json:"id"`
	CreatedAt string `json:"created_at"`
}

func (l listed) origin() listed { return l }

// newestFirst returns the items created on or after the first day of the fetch, newest first, at most limit unless it is
// 0. The API sorts by the time of creation, so the walk ends at the first item that is older.
func newestFirst[T interface{ origin() listed }](
	ctx context.Context, s *source, path string, params url.Values, key string, limit int,
) ([]T, error) {
	var out []T
	seen := make(map[int64]bool) // a new item shifts the pages, so the same item can come twice
	for items, err := range pages[T](ctx, s, path, params, key) {
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			from := item.origin()
			if textutil.Truncate(from.CreatedAt, len("2006-01-02")) < s.since {
				return out, nil
			}
			if from.ID != nil {
				if seen[*from.ID] {
					continue
				}
				seen[*from.ID] = true
			}
			if out = append(out, item); limit > 0 && len(out) >= limit {
				return out, nil
			}
		}
	}
	return out, nil
}
