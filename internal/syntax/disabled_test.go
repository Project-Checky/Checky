package syntax_test

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/syntax"
)

func switchedOff(t *testing.T, grammar syntax.Grammar, source string) []syntax.Marker {
	t.Helper()
	markers, err := syntax.NewParser().SwitchedOff(t.Context(), grammar, []byte(source))
	if err != nil {
		t.Fatal(err)
	}
	return markers
}

func TestJavaMarkersCountTests(t *testing.T) {
	found := switchedOff(t, syntax.Java, `
class A {
  @Test void runs() { run(); }
  @Disabled("flaky, " + "see #12") @Test void b() { run(); }
  // TODO enable again
  @Disabled
  @Test
  void c() { assumeTrue(false); }
  @Test
  @Ignore // works alone
  void d() { run(); }
  @DisabledOnOs(OS.WINDOWS) @Test void onOneSystem() { run(); }
  @EnabledIfSystemProperty(named = "x", matches = "y") @Test void underACondition() { run(); }
  @Tag("slow") @Flaky("KAFKA-1") @Test void quarantined() { run(); }
  // @Disabled
  @Test void commentedOut() { run(); }
  @Disabled private void helper(String prefix) { run(); }
  @Disabled void _withoutTheAnnotation() { helper("x"); }
  @Disabled("the wrapped stream cannot seek") @Override @Test public void inherited() { run(); }
  @Disabled @Test void withoutAStatement() { /* later */ }
  @Disabled @BeforeEach void setUp() { run(); }
  @Nested @org.junit.Ignore class N {
    @ParameterizedTest void g() {}
    @Disabled @Test void h() { run(); }
    @RepeatedTest(3) void i() {}
    void helper() {}
  }
}
@Disabled("inherits its tests") class B extends Base { void helper() {} }
@Ignore class C { @Ignore @Test void only() { run(); } }
`)
	equal(t, "markers", found, []syntax.Marker{
		{Line: 4, Start: 4, End: 4, Sign: "@Disabled", Name: "b", Tests: 1, Text: "flaky, see #12"},
		{Line: 6, Start: 5, End: 8, Sign: "@Disabled", Name: "c", Tests: 1, Text: "TODO enable again"},
		{Line: 10, Start: 10, End: 11, Sign: "@Ignore", Name: "d", Tests: 1, Text: "works alone"},
		{Line: 18, Start: 18, End: 18, Sign: "@Disabled", Name: "_withoutTheAnnotation", Tests: 1}, // its @Test gave way
		{Line: 22, Start: 22, End: 22, Sign: "@Ignore", Name: "N", Group: true, Tests: 2},          // h carries its own marker
		{Line: 24, Start: 24, End: 24, Sign: "@Disabled", Name: "N.h", Tests: 1},
		// No test method in the file: the class counts as one.
		{Line: 29, Start: 29, End: 29, Sign: "@Disabled", Name: "B", Group: true, Tests: 1, Text: "inherits its tests"},
		// The class around it switches off nothing more and is left out.
		{Line: 30, Start: 30, End: 30, Sign: "@Ignore", Name: "only", Tests: 1},
	})
	if found := switchedOff(t, syntax.Java, "class A { @Test void a() { assumeTrue(false); } }"); len(found) > 0 {
		t.Errorf("an assumption is no marker: %v", found)
	}
}

func TestTextNextToAJavaMarker(t *testing.T) {
	found := switchedOff(t, syntax.Java, `
class A {
  int limit = 1; // set once
  @Disabled
  @Test void bare() { run(); }

  // ignore cause the id is immutable
  @Test
  @Disabled
  void above() { run(); }

  /*
   * Ignore this test now because it could be
   * a premature optimization
   */
  @Disabled
  @Test
  void block() { run(); }

  @Disabled
  @Test
  //call the tests of the other classes
  //can be ignored when all tests run
  public void between() { run(); }

  /**
   * Checks the upgrade of one directory.
   */
  @Disabled
  @Test void documented() { run(); }

  /**
   * Compares the speed of two ways to choose a node.
   *
   * The test prints numbers and asserts nothing. So it is disabled for now,
   * anyone who wants the numbers can enable it.
   */
  @Disabled
  @Test void measured() { run(); }

  // @Test
  @Ignore
  public void commentedOut() { run(); }

  // a remark that stands by itself

  @Disabled
  @Test void behindAGap() { run(); }

  // the comment loses against the annotation
  @Disabled("""
      waits for the new store""") @Test void textBlock() { run(); }
}
`)
	type place struct {
		Start, Line, End int
		Name, Text       string
	}
	var places []place
	for _, m := range found {
		places = append(places, place{m.Start, m.Line, m.End, m.Name, m.Text})
	}
	equal(t, "markers", places, []place{
		{4, 4, 5, "bare", ""}, // the comment above stands behind other code
		// The lines shown start at the comment, the marker line stays the one Git is asked about.
		{7, 9, 10, "above", "ignore cause the id is immutable"},
		{12, 16, 18, "block", "Ignore this test now because it could be a premature optimization"},
		{20, 20, 24, "between", "call the tests of the other classes can be ignored when all tests run"},
		{29, 29, 30, "documented", ""}, // a Javadoc block says what the test does
		// Only its paragraph that speaks of the switch is taken, and the lines shown stay at the marker.
		{
			38, 38, 39, "measured",
			"The test prints numbers and asserts nothing. So it is disabled for now, anyone who wants the numbers can enable it.",
		},
		{41, 42, 43, "commentedOut", ""}, // an annotation that is commented out is no text
		{47, 47, 48, "behindAGap", ""},
		{51, 51, 52, "textBlock", "waits for the new store"},
	})
}

func TestTypeScriptMarkersCountTests(t *testing.T) {
	found := switchedOff(t, syntax.TypeScript, `
describe('x', () => {
  it('a', () => { expect(1).toBe(1); });
  // flaky on CI, see #77
  it.skip('b', () => { expect(1).toBe(1); });
  xit(`+"`"+`c`+"`"+`, () => {});
  it.skip.each([1, 2])('d %i', (n) => {});
  test('e', async () => { test.skip(); });
  test('f', async () => { test.skip(isCI, 'only on CI'); });
  it.skipIf(isCI)('g', () => {});
  it.todo('later');
  test.fixme('h', () => {});
});
describe.skip('y', () => { it('g', () => {}); test.each([1])('h', () => {}); xtest('i', () => {}); });
xdescribe('z', () => { for (const c of cases) { run(c); } });
/* the editor is rebuilt,
   see #80 */
test.describe.skip('editor', () => { test('opens', async () => {}); test('saves', async () => {}); });
`)
	equal(t, "markers", found, []syntax.Marker{
		{Line: 5, Start: 4, End: 5, Sign: "it.skip", Name: "b", Tests: 1, Text: "flaky on CI, see #77"},
		{Line: 6, Start: 6, End: 6, Sign: "xit", Name: "c", Tests: 1},
		{Line: 7, Start: 7, End: 7, Sign: "it.skip", Name: "d %i", Tests: 1},
		{Line: 14, Start: 14, End: 14, Sign: "describe.skip", Name: "y", Group: true, Tests: 2}, // i carries its own marker
		{Line: 14, Start: 14, End: 14, Sign: "xtest", Name: "i", Tests: 1},
		{Line: 15, Start: 15, End: 15, Sign: "xdescribe", Name: "z", Group: true, Tests: 1}, // no test found inside
		{
			Line: 18, Start: 16, End: 18, Sign: "test.describe.skip", Name: "editor", Group: true, Tests: 2,
			Text: "the editor is rebuilt, see #80",
		},
	})
}

func TestGoAndPHPFilesHaveNoMarkers(t *testing.T) {
	for grammar, source := range map[syntax.Grammar]string{
		syntax.Go: "it.skip(\"legacy\", func() {})\n", syntax.PHP: "<?php xit('a', function() {});\n",
	} {
		if found := switchedOff(t, grammar, source); len(found) > 0 {
			t.Errorf("%s: %v", grammar, found)
		}
	}
}
