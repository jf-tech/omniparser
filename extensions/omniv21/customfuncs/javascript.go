package customfuncs

import (
	"fmt"
	"reflect"
	"sync"

	"github.com/dop251/goja"
	"github.com/dop251/goja/ast"
	"github.com/jf-tech/go-corelib/caches"

	"github.com/jf-tech/omniparser/idr"
	"github.com/jf-tech/omniparser/transformctx"
)

const (
	argNameNode = "_node"
)

// JSProgramCache caches *jsProgram. A *jsProgram is compiled javascript, and it can be used
// across multiple goroutines and across different *goja.Runtime. If default loading cache capacity
// is not desirable, change JSProgramCache to a loading cache with a different capacity at package
// init time. Be mindful this will be shared across all use cases inside your process.
var JSProgramCache *caches.LoadingCache

// jsRuntimePool caches *goja.Runtime whose creation is expensive such that we want to have a pool
// of them to amortize the initialization cost. However, a *goja.Runtime cannot be used by two/more
// javascript's at the same time, thus the use of sync.Pool. Not user customizable.
var jsRuntimePool sync.Pool

// NodeToJSONCache caches *idr.Node to JSON translations.
var NodeToJSONCache *caches.LoadingCache

// For debugging/testing purpose, so we can easily disable all the caches. But not exported. We always
// want caching in production.
var disableCaching = false

func resetCaches() {
	JSProgramCache = caches.NewLoadingCache()
	jsRuntimePool = sync.Pool{
		New: func() interface{} {
			return goja.New()
		},
	}
	NodeToJSONCache = caches.NewLoadingCache()
}

func init() {
	resetCaches()
}

// jsProgram is a compiled javascript and the names of the global variables it creates, which have to
// be removed after each run because *goja.Runtime is reused.
type jsProgram struct {
	program *goja.Program
	// globals maps a name to true if it is declared with 'var', or to false if it is only assigned
	// to, such as 't' in "t=0; t+1".
	globals map[string]bool
	// notReusable is true if the script leaves something in *goja.Runtime that cannot be removed.
	notReusable bool
}

func compileProgram(js string) (*jsProgram, error) {
	parsed, err := goja.Parse("", js)
	if err != nil {
		return nil, err
	}
	program, err := goja.CompileAST(parsed, false)
	if err != nil {
		return nil, err
	}
	p := &jsProgram{program: program, globals: make(map[string]bool)}
	collectNames(reflect.ValueOf(parsed.Body), false, func(name string) { p.globals[name] = false })
	for _, decl := range parsed.DeclarationList {
		for _, binding := range decl.List {
			collectNames(reflect.ValueOf(binding.Target), true, func(name string) { p.globals[name] = true })
		}
	}
	if scopeToBlock(parsed) {
		// This only fails if a function and a 'var' share a name, which is not allowed in a block.
		if program, err = goja.CompileAST(parsed, false); err == nil {
			p.program = program
		} else {
			p.notReusable = true
		}
	}
	return p, nil
}

// collectNames calls found with the name of each variable that is assigned to inside the AST node v.
// isTarget tells if v itself is what gets assigned.
func collectNames(v reflect.Value, isTarget bool, found func(name string)) {
	switch v.Kind() {
	case reflect.Interface, reflect.Ptr:
		if !v.IsNil() {
			collectNames(v.Elem(), isTarget, found)
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			collectNames(v.Index(i), isTarget, found)
		}
	case reflect.Struct:
		switch node := v.Interface().(type) {
		case ast.Identifier:
			if isTarget {
				found(node.Name.String())
			}
			return
		case ast.AssignExpression:
			collectNames(reflect.ValueOf(node.Left), true, found)
			collectNames(reflect.ValueOf(node.Right), false, found)
			return
		case ast.ForIntoExpression:
			isTarget = true
		case ast.DotExpression, ast.BracketExpression:
			isTarget = false // a property gets assigned, not a variable.
		}
		for i := 0; i < v.NumField(); i++ {
			collectNames(v.Field(i), isTarget, found)
		}
	}
}

// scopeToBlock moves the script into a block if it has any 'let', 'const', 'class' or 'function' at its
// top level, and returns whether it did so. Outside of a block they would stay in *goja.Runtime for good,
// and the next run would fail with "Identifier 'x' has already been declared".
func scopeToBlock(parsed *ast.Program) bool {
	directives, found := 0, false
	for i, stmt := range parsed.Body {
		switch node := stmt.(type) {
		case *ast.LexicalDeclaration, *ast.ClassDeclaration, *ast.FunctionDeclaration:
			found = true
		case *ast.ExpressionStatement:
			// "use strict" only works at the very beginning of a script.
			if _, ok := node.Expression.(*ast.StringLiteral); ok && i == directives {
				directives++
			}
		}
	}
	if found {
		parsed.Body = append(parsed.Body[:directives:directives],
			&ast.BlockStatement{List: parsed.Body[directives:]})
	}
	return found
}

func getProgram(js string) (*jsProgram, error) {
	if disableCaching {
		return compileProgram(js)
	}
	p, err := JSProgramCache.Get(js, func(interface{}) (interface{}, error) {
		return compileProgram(js)
	})
	if err != nil {
		return nil, err
	}
	return p.(*jsProgram), nil
}

func getNodeJSON(n *idr.Node) string {
	if disableCaching {
		return idr.JSONify2(n)
	}
	j, _ := NodeToJSONCache.Get(n.ID, func(interface{}) (interface{}, error) {
		return idr.JSONify2(n), nil
	})
	return j.(string)
}

func execProgram(p *jsProgram, args map[string]interface{}) (goja.Value, error) {
	var vm *goja.Runtime
	var poolObj interface{}
	if disableCaching || p.notReusable {
		vm = goja.New()
	} else {
		poolObj = jsRuntimePool.Get()
		vm = poolObj.(*goja.Runtime)
	}
	global := vm.GlobalObject()
	// builtins are what the args and variables of this script overwrite, e.g. an arg named 'Date'.
	var builtins map[string]goja.Value
	isBuiltin := func(name string) bool {
		builtin := global.Get(name)
		if builtin == nil {
			return false
		}
		if builtins == nil {
			builtins = make(map[string]goja.Value)
		}
		builtins[name] = builtin
		return true
	}
	wipe := func(name string) {
		if builtin, found := builtins[name]; found {
			_ = vm.Set(name, builtin)
			return
		}
		_ = global.Delete(name)
	}
	defer func() {
		// wipe out all the args and variables in prep for next exec.
		for arg := range args {
			wipe(arg)
		}
		for name := range p.globals {
			wipe(name)
		}
		if poolObj != nil {
			jsRuntimePool.Put(poolObj)
		}
	}()
	for name, declared := range p.globals {
		if !isBuiltin(name) && declared {
			// A variable that 'var' itself creates cannot be deleted, one that exists already can.
			_ = vm.Set(name, goja.Undefined())
		}
	}
	for arg, val := range args {
		if _, found := p.globals[arg]; !found {
			isBuiltin(arg)
		}
		_ = vm.Set(arg, val)
	}
	return vm.RunProgram(p.program)
}

// JavaScriptWithContext is a custom_func that runs a javascript with optional arguments and
// with contextual '_node' JSON, if idr.Node is provided.
func JavaScriptWithContext(_ *transformctx.Ctx, n *idr.Node, js string, args ...interface{}) (interface{}, error) {
	if len(args)%2 != 0 {
		return nil, fmt.Errorf("number of args must be even, but got %d", len(args))
	}
	program, err := getProgram(js)
	if err != nil {
		return nil, fmt.Errorf("invalid javascript: %s", err.Error())
	}
	vmArgs := make(map[string]interface{})
	for i := 0; i < len(args)/2; i++ {
		vmArgs[args[i*2].(string)] = args[i*2+1]
	}
	if n != nil {
		vmArgs[argNameNode] = getNodeJSON(n)
	}
	v, err := execProgram(program, vmArgs)
	if err != nil {
		return nil, err
	}
	switch {
	case goja.IsNaN(v), goja.IsInfinity(v), goja.IsNull(v), goja.IsUndefined(v):
		return nil, fmt.Errorf("result is %s", v.String())
	default:
		return v.Export(), nil
	}
}

// JavaScript is a custom_func that runs a javascript with optional arguments and without contextual
// '_node' JSON provided.
func JavaScript(ctx *transformctx.Ctx, js string, args ...interface{}) (interface{}, error) {
	return JavaScriptWithContext(ctx, nil, js, args...)
}
