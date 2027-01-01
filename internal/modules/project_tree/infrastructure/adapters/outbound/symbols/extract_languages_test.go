package symbols

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// describeFacts renders the declarations of content as "name|kind|line" and its imports as "target@line".
func describeFacts(relative string, content string) ([]string, []string) {
	symbolsFound, imports := extractFacts(relative, []byte(content))
	var declared []string
	for _, symbol := range symbolsFound {
		declared = append(declared, fmt.Sprintf("%s|%s|%d", symbol.Name(), symbol.Kind(), symbol.Line()))
	}
	var targets []string
	for _, imported := range imports {
		targets = append(targets, fmt.Sprintf("%s@%d", imported.Target(), imported.Line()))
	}
	return declared, targets
}

func TestExtractJavaDeclarations(t *testing.T) {
	content := "package demo;\n\n" +
		"import java.util.List;\n" +
		"import static java.util.Collections.emptyList;\n" +
		"import java.io.*;\n\n" +
		"public class TreeView extends Base {\n" +
		"    private final int size;\n" +
		"    public static void renderTree(String name) {\n" +
		"    }\n" +
		"    @Override\n" +
		"    public String toString() { return \"\"; }\n" +
		"}\n" +
		"interface Runner {}\n" +
		"enum State { A, B }\n" +
		"record Point(int x, int y) {}\n"

	declared, imports := describeFacts("src/demo/TreeView.java", content)

	require.Equal(t, []string{
		"TreeView|class|7",
		"renderTree|method|9",
		"toString|method|12",
		"Runner|interface|14",
		"State|enum|15",
		"Point|record|16",
	}, declared)
	require.Equal(t, []string{"java.util.List@3", "java.util.Collections.emptyList@4", "java.io.*@5"}, imports)
}

func TestExtractDartDeclarations(t *testing.T) {
	content := "import 'package:flutter/material.dart';\n" +
		"import \"src/tree.dart\" show TreeNode;\n" +
		"export 'src/view.dart';\n" +
		"part 'tree_part.dart';\n\n" +
		"class TreeView extends StatelessWidget {\n" +
		"  final int size;\n" +
		"  TreeView(this.size);\n" +
		"  Widget build(BuildContext context) {\n" +
		"    if (size > 0) {\n" +
		"      return Text('x');\n" +
		"    }\n" +
		"  }\n" +
		"}\n" +
		"mixin Renders on Object {}\n" +
		"enum Mode { light, dark }\n" +
		"extension Pretty on String {}\n" +
		"typedef Callback = void Function(int);\n" +
		"void main() {\n" +
		"  print('hi');\n" +
		"}\n"

	declared, imports := describeFacts("lib/tree.dart", content)

	require.Equal(t, []string{
		"TreeView|class|6",
		"build|method|9",
		"Renders|mixin|15",
		"Mode|enum|16",
		"Pretty|extension|17",
		"Callback|type|18",
		"main|function|19",
	}, declared)
	require.Equal(t, []string{"package:flutter/material.dart@1", "src/tree.dart@2", "src/view.dart@3", "tree_part.dart@4"}, imports)
}

func TestExtractImportsOfEachLanguage(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{
			name:    "main.go",
			content: "package main\n\nimport \"fmt\"\n\nimport (\n\t\"os\"\n\tstr \"strings\"\n\t_ \"embed\"\n)\n",
			want:    []string{"fmt@3", "os@6", "strings@7", "embed@8"},
		},
		{
			name:    "web/card.templ",
			content: "package web\n\nimport \"github.com/a/b\"\n\ntempl Card() {}\n",
			want:    []string{"github.com/a/b@3"},
		},
		{
			name:    "web/app.ts",
			content: "import React from 'react';\nimport './styles.css';\nimport { a } from \"./lib/a\";\nexport * from './b';\nconst c = require('./c');\nconst d = await import('./d');\n",
			want:    []string{"react@1", "./styles.css@2", "./lib/a@3", "./b@4", "./c@5", "./d@6"},
		},
		{
			name:    "lib/lib.rs",
			content: "use std::collections::HashMap;\npub use crate::util::{a, b};\nmod worker;\npub mod inner {}\n",
			want:    []string{"std::collections::HashMap@1", "crate::util::{a, b}@2", "worker@3"},
		},
		{
			name:    "tools/tool.py",
			content: "import os, sys\nimport a.b as ab\nfrom .pkg import thing\nfrom ..up import other\ndef f():\n    import inside\n",
			want:    []string{"os@1", "sys@1", "a.b@2", ".pkg@3", "..up@4", "inside@6"},
		},
		{
			name:    "tools/wrapped.py",
			content: "from .pkg import (\n    a,\n    b,\n)\n",
			want:    []string{".pkg@1"},
		},
		{
			name:    "web/wrapped.ts",
			content: "import {\n  a,\n  b,\n} from './x';\nexport {\n  c,\n} from './y';\n",
			want:    []string{"./x@1", "./y@5"},
		},
		{
			name:    "web/semicolonless.ts",
			content: "export { a }\nimport c from './c'\nimport './polyfill'\nexport {}\nexport {\n  d\n}\nfrom './d'\n",
			want:    []string{"./c@2", "./polyfill@3", "./d@5"},
		},
		{
			name:    "lib/wrapped.rs",
			content: "use std::{\n    fs,\n    io,\n};\nmod worker;\n",
			want:    []string{"std::{ fs, io, }@1", "worker@5"},
		},
		{
			name:    "lib/wrapped.dart",
			content: "import\n  'package:x/y.dart';\nexport 'z.dart';\n",
			want:    []string{"package:x/y.dart@1", "z.dart@3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, imports := describeFacts(tt.name, tt.content)
			require.Equal(t, tt.want, imports)
		})
	}
}

// Declarations keep their existing kinds and line numbers for the languages that were already indexed.
func TestExtractKeepsTheDeclarationsOfTheExistingLanguages(t *testing.T) {
	declared, _ := describeFacts("pkg/g.go", "package pkg\n\ntype Greeter struct{}\n\nfunc (g Greeter) HelloWorld() string { return \"hi\" }\n")
	require.Equal(t, []string{"Greeter|struct|3", "HelloWorld|method|5"}, declared)

	pythonDeclared, _ := describeFacts("tools/tool.py", "class DiffTool:\n    def render_diff(self):\n        pass\n")
	require.Equal(t, []string{"DiffTool|class|1", "render_diff|method|2"}, pythonDeclared)
}

// A package-private method and the constructors of a Java class are declarations too.
func TestExtractJavaPackagePrivateMembersAndConstructors(t *testing.T) {
	content := "class Box {\n" +
		"    Box(int size) {\n" +
		"    }\n" +
		"    void resize(int n) {\n" +
		"    }\n" +
		"    static String label() {\n" +
		"        return \"x\";\n" +
		"    }\n" +
		"    public Box() {\n" +
		"    }\n" +
		"    void call() {\n" +
		"        helper(1);\n" +
		"        new Thread(() -> {\n" +
		"        });\n" +
		"    }\n" +
		"}\n"

	declared, _ := describeFacts("src/Box.java", content)

	require.Equal(t, []string{
		"Box|class|1",
		"Box|constructor|2",
		"resize|method|4",
		"label|method|6",
		"Box|constructor|9",
		"call|method|11",
	}, declared)
}
