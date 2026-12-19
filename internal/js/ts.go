package js

import (
	"fmt"
	"strings"

	"github.com/evanw/esbuild/pkg/api"
)

// TypeScript to JavaScript when a module loads: types are stripped with esbuild, nothing else is lowered (QuickJS runs
// modern JavaScript): enums and namespaces become plain code, type-only imports go, everything else stays.

// IsTypeScript is whether a module path is TypeScript.
func IsTypeScript(path string) bool {
	return strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".mts") || strings.HasSuffix(path, ".cts")
}

const diagnosticsShown = 5

// StripTypes strips the types from a TypeScript module. An error names the file, then each problem as
// `file:line:column: message`.
func StripTypes(path, source string) (string, error) {
	result := api.Transform(source, api.TransformOptions{
		Loader:     api.LoaderTS,
		Sourcefile: path,
		Target:     api.ESNext,
		Charset:    api.CharsetUTF8,
		LogLevel:   api.LogLevelSilent,
	})
	if len(result.Errors) > 0 {
		var message strings.Builder
		message.WriteString(path + ": TypeScript did not parse:")
		for index, problem := range result.Errors {
			if index == diagnosticsShown {
				break
			}
			message.WriteString("\n")
			message.WriteString(describeProblem(path, problem))
		}
		return "", fmt.Errorf("%s", message.String())
	}
	return string(result.Code), nil
}

func describeProblem(path string, problem api.Message) string {
	if problem.Location == nil {
		return path + ": " + problem.Text
	}
	return fmt.Sprintf("%s:%d:%d: %s", path, problem.Location.Line, problem.Location.Column+1, problem.Text)
}
