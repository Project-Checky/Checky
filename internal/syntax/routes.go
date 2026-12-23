package syntax

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Route is an HTTP endpoint that annotations of a Java method declare.
type Route struct {
	Method     string // "ANY" when no annotation names one
	Path       string
	Unresolved bool // Path is the expression in the source, because a part of it has no known value
	Line       int  // of the annotation
	Handler    string
}

// Constants are the String constants of a Java class: name to value.
type Constants map[string]string

var (
	springRoutes = map[string]string{
		"GetMapping": "GET", "PostMapping": "POST", "PutMapping": "PUT", "DeleteMapping": "DELETE", "PatchMapping": "PATCH",
	}
	jaxRSVerbs  = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD"}
	httpVerbs   = append(slices.Clip(jaxRSVerbs), "OPTIONS", "TRACE")
	routeMarker = regexp.MustCompile(`@(?:[\w$.]+\.)?(?:Path|(?:Request|Get|Post|Put|Delete|Patch)Mapping)\b`)
)

// Routes returns the endpoints of a Java file, in the order of the file. It reads the annotations of Spring and JAX-RS.
//
// constantsOf returns the constants of another class by its full name, nil when the repository does not have it. It may
// call p.Constants. An error of it ends the reading.
func (p *Parser) Routes(ctx context.Context, src []byte, constantsOf func(class string) (Constants, error)) ([]Route, error) {
	if !mayHaveRoutes(src) {
		return nil, nil
	}
	var routes []Route
	var lookupErr error
	err := p.read(ctx, Java, src, func(t *tree) {
		file := newJavaFile(t, func(class string) Constants {
			if lookupErr != nil {
				return nil
			}
			constants, err := constantsOf(class)
			if err != nil {
				lookupErr = fmt.Errorf("constants of %s: %w", class, err)
			}
			return constants
		})
		routes = routesIn(t.rootNode(), file.constant)
	})
	if err != nil {
		return nil, err
	}
	if lookupErr != nil {
		return nil, lookupErr
	}
	return routes, nil
}

// mayHaveRoutes is a quick check, so files without routes are not parsed.
func mayHaveRoutes(src []byte) bool {
	return bytes.Contains(src, []byte("Mapping(")) || bytes.Contains(src, []byte("@Path")) ||
		bytes.Contains(src, []byte("Mapping\n")) || routeMarker.Match(src)
}

// Constants returns the String constants of a top-level class by its full name, nil when src does not declare it. A
// constant that needs another class has no value and is left out.
func (p *Parser) Constants(ctx context.Context, src []byte, class string) (Constants, error) {
	var constants Constants
	err := p.read(ctx, Java, src, func(t *tree) {
		file := newJavaFile(t, nil)
		scope, ok := file.classes[lastSegment(class)]
		if !ok || strings.TrimSuffix(class, scope.owner) != packagePrefix(file.pkg) {
			return
		}
		constants = make(Constants, len(scope.fields))
		for name := range scope.fields {
			if value, ok := scope.constant(name); ok {
				constants[name] = value
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return constants, nil
}

func packagePrefix(name string) string {
	if name == "" {
		return ""
	}
	return name + "."
}

// routesIn returns the routes of the types a node declares and of the types inside them.
func routesIn(container node, outer resolver) []Route {
	var routes []Route
	for _, declaration := range container.parts() {
		body := declaration.field("body")
		if !isJavaType(declaration) || !body.exists() {
			continue
		}
		constant := newClassScope(declaration, body, outer).constant
		class := annotationsOf(declaration)
		for _, method := range body.named() {
			if method.kind() == "method_declaration" {
				routes = append(routes, routesOf(method, class, constant)...)
			}
		}
		routes = append(routes, routesIn(body, constant)...)
	}
	return routes
}

func isJavaType(declaration node) bool {
	switch declaration.kind() {
	case "class_declaration", "interface_declaration", "record_declaration", "enum_declaration":
		return true
	}
	return false
}

// routesOf returns the routes of one method: every verb with every path of the class and every path of the method.
func routesOf(method node, class annotations, constant resolver) []Route {
	var routes []Route
	handler := method.field("name").text()
	own := annotationsOf(method)
	controller := class.get("RequestMapping")
	add := func(verb string, parent, local, at node) {
		for _, prefix := range pathsOf(parent, constant) {
			for _, suffix := range pathsOf(local, constant) {
				path := join(prefix, suffix)
				routes = append(routes, Route{
					Method: verb, Path: path.text, Unresolved: path.unresolved, Line: at.line(), Handler: handler,
				})
			}
		}
	}
	for _, annotation := range own {
		verb, isSpring := springRoutes[annotation.name]
		switch {
		case isSpring || annotation.name == "RequestMapping":
			verbs := requestMethods(controller)
			if isSpring {
				verbs = append(verbs, verb)
			} else {
				verbs = append(verbs, requestMethods(annotation.node)...)
			}
			if len(verbs) == 0 {
				verbs = []string{"ANY"}
			}
			slices.Sort(verbs)
			for _, verb := range slices.Compact(verbs) {
				add(verb, controller, annotation.node, annotation.node)
			}
		case slices.Contains(jaxRSVerbs, annotation.name):
			add(annotation.name, class.get("Path"), own.get("Path"), annotation.node)
		}
	}
	return routes
}

type annotation struct {
	name string // without its package
	node node
}

type annotations []annotation

// get returns the annotation with that name. The node does not exist when there is none.
func (a annotations) get(name string) node {
	for _, annotation := range a {
		if annotation.name == name {
			return annotation.node
		}
	}
	return node{}
}

func annotationsOf(declaration node) annotations {
	var found annotations
	for _, child := range modifiersOf(declaration).named() {
		if child.kind() != "annotation" && child.kind() != "marker_annotation" {
			continue
		}
		name := lastSegment(child.field("name").text())
		// Of an annotation that is written twice the last one counts, in the place of the first.
		if at := slices.IndexFunc(found, func(a annotation) bool { return a.name == name }); at >= 0 {
			found[at].node = child
		} else {
			found = append(found, annotation{name: name, node: child})
		}
	}
	return found
}

func modifiersOf(declaration node) node {
	for _, child := range declaration.named() {
		if child.kind() == "modifiers" {
			return child
		}
	}
	return node{}
}

// argument returns the values of an annotation argument, several for "{a, b}". The first name that is given counts. The
// name of an argument without one is "value".
func argument(annotation node, names ...string) []node {
	given := make(map[string]node)
	for _, child := range annotation.field("arguments").parts() {
		if child.kind() == "element_value_pair" {
			given[child.field("key").text()] = child.field("value")
		} else {
			given["value"] = child
		}
	}
	for _, name := range names {
		value, ok := given[name]
		switch {
		case !ok:
			continue
		case value.kind() == "element_value_array_initializer":
			return value.parts()
		case value.exists():
			return []node{value}
		}
		return nil
	}
	return nil
}

// requestMethods returns the verbs of @RequestMapping(method = {RequestMethod.GET, ...}).
func requestMethods(mapping node) []string {
	var verbs []string
	for _, item := range argument(mapping, "method") {
		if verb := lastSegment(item.text()); slices.Contains(httpVerbs, verb) {
			verbs = append(verbs, verb)
		}
	}
	return verbs
}

// routePath is a path, or the source of the expression that stands for it when its value is not known.
type routePath struct {
	text       string
	unresolved bool
}

func pathsOf(annotation node, constant resolver) []routePath {
	var paths []routePath
	for _, item := range argument(annotation, "path", "value") {
		if value, ok := javaString(item, constant); ok {
			paths = append(paths, routePath{text: value})
		} else {
			paths = append(paths, routePath{text: item.text(), unresolved: true})
		}
	}
	if len(paths) == 0 {
		return []routePath{{}}
	}
	return paths
}

func join(prefix, suffix routePath) routePath {
	if prefix.unresolved || suffix.unresolved {
		var expressions []string
		for _, part := range []routePath{prefix, suffix} {
			switch {
			case part.unresolved:
				expressions = append(expressions, part.text)
			case part.text != "":
				expressions = append(expressions, quoted(part.text))
			}
		}
		return routePath{text: strings.Join(expressions, " + "), unresolved: true}
	}
	base := strings.Trim(prefix.text, "/")
	switch {
	case base == "":
		return routePath{text: "/" + strings.TrimLeft(suffix.text, "/")}
	case suffix.text == "":
		return routePath{text: "/" + strings.TrimLeft(prefix.text, "/")}
	}
	return routePath{text: "/" + base + "/" + strings.TrimLeft(suffix.text, "/")}
}

// quoted returns s as a string of the source.
func quoted(s string) string {
	text, err := jsontext.AppendQuote(nil, s)
	if err != nil { // s is not UTF-8, which no text of this package is
		return `"` + s + `"`
	}
	return string(text)
}
