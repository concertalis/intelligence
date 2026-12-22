package analyze_test

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/concertalis/intelligence/analyze"
)

func ExampleAnalyze() {
	dir, err := os.MkdirTemp("", "analyze-example-")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	files := map[string]string{
		"go.mod": "module example.com/greeter\n\ngo 1.27\n",
		"greeter.go": `package greeter

// Greeter greets.
type Greeter struct{}

// Hello returns a greeting.
func (g *Greeter) Hello() string { return "hello" }
`,
	}
	for name, content := range files {
		if writeErr := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(content), 0o600); writeErr != nil {
			fmt.Println(writeErr)
			return
		}
	}

	result, err := analyze.Analyze(analyze.Request{Dir: dir})
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println("complete:", result.Complete())
	for _, node := range result.Graph.Nodes {
		fmt.Println(node.Kind, node.ID, node.Name)
	}
	for _, edge := range result.Graph.Edges {
		fmt.Println(edge.Kind, edge.From, "->", edge.To)
	}
	fmt.Println("valid:", result.Graph.Validate() == nil)
	// Output:
	// complete: true
	// package package:example.com/greeter greeter
	// symbol symbol:example.com/greeter.Greeter.Hello Greeter.Hello
	// type type:example.com/greeter.Greeter Greeter
	// declares package:example.com/greeter -> symbol:example.com/greeter.Greeter.Hello
	// declares package:example.com/greeter -> type:example.com/greeter.Greeter
	// valid: true
}
