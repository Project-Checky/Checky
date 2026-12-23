package syntax_test

import (
	"slices"
	"testing"

	"github.com/Project-Checky/Checky/internal/syntax"
)

// callsIn returns the calls of a test class with the given body, sorted, with "{}" for an open segment.
func callsIn(t *testing.T, body string) []string {
	t.Helper()
	calls, err := syntax.NewParser().HTTPCalls(t.Context(), []byte("class OrderTest {\n"+body+"\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, call := range calls {
		texts = append(texts, callText(call))
	}
	slices.Sort(texts)
	return texts
}

func TestHTTPCallsReadTheFormsATestBuildsAPathIn(t *testing.T) {
	equal(t, "calls", callsIn(t, `
        private static final String BASE = "/api/orders/";

        private String itemsUrl(long id) {
            return "/api/orders/" + id + "/items";
        }

        void calls(long id) {
            request.get("/api/orders/" + order.getId() + "/notes", HttpStatus.OK, String.class);
            request.delete("/api/orders/" + id + "?force=" + force, HttpStatus.OK);
            mockMvc.perform(post("/api/orders/{id}/cancel", id));
            request.put(String.format("/api/orders/%d/items/%s", id, name), item, HttpStatus.OK);
            request.patchWithResponseBody("/api/orders/%d".formatted(id), order, Order.class, HttpStatus.OK);
            String url = "/api/orders/" + id;
            request.getList(url + "/lines", HttpStatus.OK, String.class);
            request.get(BASE + id + "/state", HttpStatus.OK, String.class);
            request.postWithResponseBody(this.itemsUrl(id), item, Item.class, HttpStatus.CREATED);
            request.performMvcRequest(MockMvcRequestBuilders.multipart(HttpMethod.PUT, "/api/orders/" + id + "/file"));
            mockMvc.perform(multipart("/api/orders/upload"));
            mockMvc.perform(request(RequestMethod.DELETE, "/api/orders/{id}/file", id));
            // A variable of the method is read inside a lambda. The parameter of the lambda is open.
            String parts = "/api/orders/" + id + "/parts";
            names.forEach(part -> request.delete(parts + "/" + part, HttpStatus.OK));
        }
    `), []string{
		"DELETE /api/orders/{}",
		"DELETE /api/orders/{}/file",
		"DELETE /api/orders/{}/parts/{}",
		"GET /api/orders/{}/lines",
		"GET /api/orders/{}/notes",
		"GET /api/orders/{}/state",
		"PATCH /api/orders/{}",
		"POST /api/orders/upload",
		"POST /api/orders/{}/cancel",
		"POST /api/orders/{}/items",
		"PUT /api/orders/{}/file",
		"PUT /api/orders/{}/items/{}",
	})
}

func TestHTTPCallsLeaveOutWhatTheFileDoesNotState(t *testing.T) {
	equal(t, "calls", callsIn(t, `
        private String url = "/api/orders/field";
        private String later = "/api/orders/field";
        private String base = "/api/orders";

        @BeforeEach
        void init() {
            base = "/api/invoices";
        }

        void other() {
            String url = "/api/orders/other";
        }

        void shadows(List<String> urls, boolean flag, long id) {
            urls.forEach(url -> request.get(url, HttpStatus.OK, String.class));  // a parameter of a lambda
            for (String url : urls) {
                request.get(url, HttpStatus.OK, String.class);                   // a loop variable
            }
            if (flag) {
                String scoped = "/api/orders/scoped";
            }
            request.get(scoped, HttpStatus.OK, String.class);                    // declared in a block that has ended
            String later;
            later = urls.get(0);
            request.get(later, HttpStatus.OK, String.class);                     // a local without a value, not the field
            String path = "/api/orders";
            path += "/" + id + "/items";
            request.get(path, HttpStatus.OK, String.class);                      // assigned again
            request.get(base + "/" + id, HttpStatus.OK, String.class);           // a field that set-up assigns
            request.get("/api/orders//items", HttpStatus.OK, String.class);      // an empty segment
        }

        void calls(String url, URI created, String first, String second) {
            request.get(url, HttpStatus.OK, String.class);                       // a parameter, not the field
            request.get(String.valueOf(created), HttpStatus.OK, String.class);   // from the answer of a request
            request.get("/api/orders/" + first + second, HttpStatus.OK, String.class);  // may hide a slash
            request.get(Paths.ORDERS + "/latest", HttpStatus.OK, String.class);  // a constant of another file
            request.get("""
                /api/orders/latest""", HttpStatus.OK, String.class);
            describe("/api/orders/latest");                                      // no HTTP verb
            getter("/api/orders/latest");
            headers.put("Location", "/api/orders/latest");                       // the path is not the first argument
        }
    `), nil)
}

func TestHTTPCallsNameEachCallOnce(t *testing.T) {
	// The second path puts a value into the open segment in another way.
	equal(t, "calls", callsIn(t, `void a() { get("/orders/" + id); get("/orders/a" + id); get("/orders/{id}"); }`),
		[]string{"GET /orders/{}"})
}

func TestSegments(t *testing.T) {
	open := syntax.Segment{Open: true}
	for path, want := range map[string][]syntax.Segment{
		"/api/orders/{id}/": {{Text: "api"}, {Text: "orders"}, open},
		"/files/**":         {{Text: "files"}, open},
		"/a//b":             {{Text: "a"}, {}, {Text: "b"}}, // an empty segment is not open
		"/":                 {{}},
	} {
		equal(t, path, syntax.Segments(path), want)
	}
}
