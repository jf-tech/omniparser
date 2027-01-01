package customfuncs

import (
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/jf-tech/omniparser/idr"
)

const (
	noCache   = false
	withCache = true
)

func prepCachesForTest(cache bool) {
	disableCaching = !cache
	resetCaches()
}

func TestJavaScript(t *testing.T) {
	sp, err := idr.NewJSONStreamReader(strings.NewReader(`
		{
			"a": "one",
			"b": 2
		}`),
		".")
	assert.NoError(t, err)
	testNode, err := sp.Read()
	assert.NoError(t, err)

	for _, test := range []struct {
		name     string
		js       string
		args     []interface{}
		err      string
		expected interface{}
	}{
		// all success cases
		{
			name:     "no args",
			js:       "1+2+3+4",
			args:     nil,
			err:      "",
			expected: int64(10),
		},
		{
			name:     "with args but not using _node",
			js:       "(F - 32) * 5 / 9",
			args:     []interface{}{"F", 104},
			err:      "",
			expected: int64(40),
		},
		{
			name:     "with args and use _node",
			js:       "var n = JSON.parse(_node); n.a + delim + n.b",
			args:     []interface{}{"delim", "-"},
			err:      "",
			expected: "one-2",
		},
		{
			name:     "#issue-221: verify ES6 String.prototype.replaceAll() implementation",
			js:       "\"tic tac toe\".replaceAll('t', 'b');",
			args:     nil,
			err:      "",
			expected: "bic bac boe",
		},
		// all error cases
		{
			name:     "num of args wrong",
			js:       "",
			args:     []interface{}{"delim"},
			err:      "number of args must be even, but got 1",
			expected: nil,
		},
		{
			name:     "invalid javascript",
			js:       "var;",
			args:     nil,
			err:      "invalid javascript: SyntaxError: (anonymous): Line 1:4 Unexpected token ; (and 1 more errors)",
			expected: nil,
		},
		{
			name:     "variable declared twice",
			js:       "let a = 1; let a = 2; a",
			args:     nil,
			err:      "invalid javascript: SyntaxError: Identifier 'a' has already been declared at 1:16",
			expected: nil,
		},
		{
			name:     "javascript throws",
			js:       "throw 'failure';",
			args:     nil,
			err:      "failure at <eval>:1:1(1)",
			expected: nil,
		},
		{
			name:     "result undefined",
			js:       "",
			args:     nil,
			err:      "result is undefined",
			expected: nil,
		},
		{
			name:     "result NaN",
			js:       "0/0",
			args:     nil,
			err:      "result is NaN",
			expected: nil,
		},
		{
			name:     "result null",
			js:       "null",
			args:     nil,
			err:      "result is null",
			expected: nil,
		},
		{
			name:     "result infinity",
			js:       "Infinity + 3",
			args:     nil,
			err:      "result is Infinity",
			expected: nil,
		},
	} {
		testFn := func(t *testing.T) {
			var ret interface{}
			var err error
			if strings.Contains(test.js, "_node") {
				ret, err = JavaScriptWithContext(nil, testNode, test.js, test.args...)
			} else {
				ret, err = JavaScript(nil, test.js, test.args...)
			}
			if test.err != "" {
				assert.Error(t, err)
				assert.Equal(t, test.err, err.Error())
				assert.Nil(t, ret)
			} else {
				assert.NoError(t, err)
				assert.Equal(t, test.expected, ret)
			}
		}
		t.Run(test.name+" (without cache)", func(t *testing.T) {
			prepCachesForTest(noCache)
			testFn(t)
		})
		t.Run(test.name+" (with cache)", func(t *testing.T) {
			prepCachesForTest(withCache)
			resetCaches()
			testFn(t)
		})
	}
}

func TestJavaScriptClearVarsAfterRunProgram(t *testing.T) {
	prepCachesForTest(noCache)
	r, err := JavaScript(nil, `v1 + v2`, "v1", 1, "v2", 2)
	assert.NoError(t, err)
	assert.Equal(t, int64(3), r)
	// Note v1 should be cleared before second run.
	r, err = JavaScript(nil, `v3 + v4 + v1`, "v3", 10, "v4", 20)
	assert.Error(t, err)
	assert.Equal(t, `ReferenceError: v1 is not defined at <eval>:1:11(3)`, err.Error())
	assert.Nil(t, r)
	// Run again without using v1.
	r, err = JavaScript(nil, `v3 + v4`, "v3", 10, "v4", 20)
	assert.NoError(t, err)
	assert.Equal(t, int64(30), r)
}

func TestJavaScriptRunsAreIndependent(t *testing.T) {
	for _, test := range []struct {
		name     string
		js       string
		expected []interface{} // the results for x = 1 and then x = 2.
	}{
		{
			name:     "var",
			js:       "var s; if (x == 1) { s = 'one' } s || 'other'",
			expected: []interface{}{"one", "other"},
		},
		{
			name:     "var with destructuring",
			js:       "if (x == 1) { var {a, b: [c]} = {a: 1, b: [2]} } typeof a + typeof c",
			expected: []interface{}{"numbernumber", "undefinedundefined"},
		},
		{
			name:     "var with the name of an arg",
			js:       "var x = x || 5; x = x * 2; x",
			expected: []interface{}{int64(2), int64(4)},
		},
		{
			name:     "no declaration",
			js:       "if (x == 1) { s = 'one' } typeof s",
			expected: []interface{}{"string", "undefined"},
		},
		{
			name: "no declaration, in patterns and loops",
			js: `if (x == 1) { [a, {b}] = [1, {b: 2}]; for (c in {k: 0}) {} for ([].p of [3]) {} }
				typeof a + typeof b + typeof c`,
			expected: []interface{}{"numbernumberstring", "undefinedundefinedundefined"},
		},
		{
			name:     "let",
			js:       "let s = x * 2; s + 1",
			expected: []interface{}{int64(3), int64(5)},
		},
		{
			name: "const and class in strict mode",
			js: `'use strict'; const s = x * 2; class A { get() { return s } }
				new A().get() + (function() { return this === undefined ? 1 : 100 })()`,
			expected: []interface{}{int64(3), int64(5)},
		},
		{
			name:     "function",
			js:       "function s() { return x * 2 } s() + 1",
			expected: []interface{}{int64(3), int64(5)},
		},
		{
			name:     "function and var of the same name",
			js:       "let y = x * 2; function s() { return y } var s; s() + 1",
			expected: []interface{}{int64(3), int64(5)},
		},
		{
			name:     "overwritten built-ins",
			js:       "var Number = x; Math = x; Number + Math",
			expected: []interface{}{int64(2), int64(4)},
		},
	} {
		testFn := func(t *testing.T) {
			for i, expected := range test.expected {
				ret, err := JavaScript(nil, test.js, "x", i+1)
				assert.NoError(t, err)
				assert.Equal(t, expected, ret)
				// Other scripts must not see any of it either.
				ret, err = JavaScript(nil, "typeof s + typeof x + Number('1') + Math.abs(-1)")
				assert.NoError(t, err)
				assert.Equal(t, "undefinedundefined11", ret)
			}
		}
		t.Run(test.name+" (without cache)", func(t *testing.T) {
			prepCachesForTest(noCache)
			testFn(t)
		})
		t.Run(test.name+" (with cache)", func(t *testing.T) {
			prepCachesForTest(withCache)
			testFn(t)
		})
	}
}

func TestJavaScriptArgNamedLikeBuiltin(t *testing.T) {
	prepCachesForTest(withCache)
	r, err := JavaScript(nil, `Date.substring(0, 4)`, "Date", "20270101")
	assert.NoError(t, err)
	assert.Equal(t, "2027", r)
	r, err = JavaScript(nil, `new Date(0).getTime()`)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), r)
}

// go test -bench=. -benchmem -benchtime=30s
// BenchmarkJavaScriptWithNoCache-8             	  371036	     96020 ns/op	  149597 B/op	    1860 allocs/op
// BenchmarkJavaScriptWithCache-8               	36966369	       976.9 ns/op	     177 B/op	       8 allocs/op
// BenchmarkConcurrentJavaScriptWithNoCache-8   	    3368	  10797315 ns/op	29926101 B/op	  372172 allocs/op
// BenchmarkConcurrentJavaScriptWithCache-8     	  199069	    181978 ns/op	   36569 B/op	    1750 allocs/op

var (
	benchTitles  = []string{"", "Dr", "Sir"}
	benchNames   = []string{"", "Jane", "John"}
	benchResults = []string{"", "Dr Jane", "Sir John"}
)

func benchmarkJavaScript(b *testing.B) {
	for i := 0; i < b.N; i++ {
		ret, err := JavaScript(nil, `
			if (!title) {
				""
			} else if (!name) {
				""
			} else {
				title + " " + name
			}`,
			"title", benchTitles[i%len(benchTitles)],
			"name", benchNames[i%len(benchNames)])
		if err != nil {
			b.FailNow()
		}
		if ret != benchResults[i%len(benchResults)] {
			b.FailNow()
		}
	}
}

func BenchmarkJavaScriptWithNoCache(b *testing.B) {
	prepCachesForTest(noCache)
	benchmarkJavaScript(b)
}

func BenchmarkJavaScriptWithCache(b *testing.B) {
	prepCachesForTest(withCache)
	benchmarkJavaScript(b)
}

func concurrentBenchmarkJavaScript(b *testing.B) {
	concurrency := 200
	for i := 0; i < b.N; i++ {
		wg := &sync.WaitGroup{}
		wg.Add(concurrency)
		for j := 0; j < concurrency; j++ {
			index := i
			go func() {
				defer wg.Done()
				ret, err := JavaScript(nil, `
					if (!title) {
						""
					} else if (!name) {
						""
					} else {
						title + " " + name
					}`,
					"title", benchTitles[index%len(benchTitles)],
					"name", benchNames[index%len(benchNames)])
				if err != nil {
					b.FailNow()
				}
				if ret != benchResults[index%len(benchResults)] {
					b.FailNow()
				}
			}()
		}
		wg.Wait()
	}
}

func BenchmarkConcurrentJavaScriptWithNoCache(b *testing.B) {
	prepCachesForTest(noCache)
	concurrentBenchmarkJavaScript(b)
}

func BenchmarkConcurrentJavaScriptWithCache(b *testing.B) {
	prepCachesForTest(withCache)
	concurrentBenchmarkJavaScript(b)
}
