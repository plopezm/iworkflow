package relayproto_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"iworkflow/internal/core/relayproto"
	"iworkflow/internal/core/relayproto/relayprototest"
)

// The master never sends a credential to a node (S9, S14): git credentials stay on the master, and the agent logins are
// configured by hand on each node. These tests check the wire types themselves, so a field that would carry a credential
// fails here before any request is built.

// wireTypes are the exported structs the master and a node exchange: JSON bodies, the handshake answer, the events and
// the terminal frames, and the branch bundle answer.
var wireTypes = []reflect.Type{
	reflect.TypeOf(relayproto.WorktreePathRequest{}),
	reflect.TypeOf(relayproto.WorktreeFileRequest{}),
	reflect.TypeOf(relayproto.WorktreeFileResult{}),
	reflect.TypeOf(relayproto.WorktreeBaseResult{}),
	reflect.TypeOf(relayproto.WorktreeImageRequest{}),
	reflect.TypeOf(relayproto.WorktreeImageResult{}),
	reflect.TypeOf(relayproto.WorktreeFilesResult{}),
	reflect.TypeOf(relayproto.WorktreeChange{}),
	reflect.TypeOf(relayproto.WorktreeChangesResult{}),
	reflect.TypeOf(relayproto.WorktreeSearchRequest{}),
	reflect.TypeOf(relayproto.SearchMatch{}),
	reflect.TypeOf(relayproto.SearchFile{}),
	reflect.TypeOf(relayproto.WorktreeSearchResult{}),
	reflect.TypeOf(relayproto.AgentProgram{}),
	reflect.TypeOf(relayproto.AgentProgramsResult{}),
	reflect.TypeOf(relayproto.Hello{}),
	reflect.TypeOf(relayproto.Event{}),
	reflect.TypeOf(relayproto.Frame{}),
	reflect.TypeOf(relayproto.BundleHeader{}),
	reflect.TypeOf(relayproto.BundleResult{}),
	reflect.TypeOf(relayproto.CreateWorktreeRequest{}),
	reflect.TypeOf(relayproto.CreateWorktreeResult{}),
	reflect.TypeOf(relayproto.WorktreeExistsRequest{}),
	reflect.TypeOf(relayproto.WorktreeExistsResult{}),
	reflect.TypeOf(relayproto.RemoveWorktreeRequest{}),
	reflect.TypeOf(relayproto.ErrorResponse{}),
	reflect.TypeOf(relayproto.CommitWorktreeRequest{}),
	reflect.TypeOf(relayproto.CommitWorktreeResult{}),
	reflect.TypeOf(relayproto.BranchBundleRequest{}),
	reflect.TypeOf(relayproto.BranchBundleResult{}),
	reflect.TypeOf(relayproto.WorktreeDiffRequest{}),
	reflect.TypeOf(relayproto.WorktreeDiffResult{}),
	reflect.TypeOf(relayproto.WorktreeTreeRequest{}),
	reflect.TypeOf(relayproto.WorktreeTreeResult{}),
	reflect.TypeOf(relayproto.TreeEntry{}),
	reflect.TypeOf(relayproto.WorktreeWriteRequest{}),
	reflect.TypeOf(relayproto.WorktreeWriteResult{}),
	reflect.TypeOf(relayproto.WorktreeSymbolsRequest{}),
	reflect.TypeOf(relayproto.WorktreeSymbol{}),
	reflect.TypeOf(relayproto.WorktreeSymbolsResult{}),
	reflect.TypeOf(relayproto.WorktreeDefinitionsRequest{}),
	reflect.TypeOf(relayproto.WorktreeDefinition{}),
	reflect.TypeOf(relayproto.WorktreeDefinitionsResult{}),
	reflect.TypeOf(relayproto.WorktreeImportsRequest{}),
	reflect.TypeOf(relayproto.WorktreeLocation{}),
	reflect.TypeOf(relayproto.WorktreeImportsResult{}),
	reflect.TypeOf(relayproto.TerminalOpen{}),
	reflect.TypeOf(relayproto.TerminalResize{}),
	reflect.TypeOf(relayproto.TerminalExit{}),
}

// nonWireTypes are the exported structs that never cross the wire, with the reason. Every other exported struct of the
// package must be in wireTypes, so a new one cannot escape the check.
var nonWireTypes = map[string]string{
	"Identity":             "the certificate and its private key, loaded from disk and presented in the TLS handshake, never in a request",
	"Terminal":             "the client handle of a terminal stream; its fields are unexported",
	"EventStream":          "the client handle of an event stream; its fields are unexported",
	"RemoteError":          "the error a master builds from a refused answer; it is never encoded",
	"VersionMismatchError": "the error a master builds from a 426 answer; it is never encoded",
}

// credentialFields walks a type by reflection, through pointers, slices, arrays, maps and nested structs, and returns the
// path of every field whose Go or JSON name is credential-like.
func credentialFields(t reflect.Type, path string, seen map[reflect.Type]bool) []string {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array || t.Kind() == reflect.Map {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return nil
	}
	seen[t] = true
	var found []string
	for i := range t.NumField() {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		where := path + "." + field.Name
		jsonName := strings.Split(field.Tag.Get("json"), ",")[0]
		if relayprototest.IsCredentialName(field.Name) || relayprototest.IsCredentialName(jsonName) {
			found = append(found, where)
		}
		found = append(found, credentialFields(field.Type, where, seen)...)
	}
	return found
}

// exportedStructNames returns the names of the exported struct types declared in the package's non-test files.
func exportedStructNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	var names []string
	fset := token.NewFileSet()
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, entry.Name(), nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || gen.Tok != token.TYPE {
				continue
			}
			for _, spec := range gen.Specs {
				typ, ok := spec.(*ast.TypeSpec)
				if !ok || !typ.Name.IsExported() {
					continue
				}
				if _, isStruct := typ.Type.(*ast.StructType); isStruct {
					names = append(names, typ.Name.Name)
				}
			}
		}
	}
	return names
}

// TestWireTypesCarryNoCredentialFields walks every wire type and fails on any field whose name suggests a credential.
func TestWireTypesCarryNoCredentialFields(t *testing.T) {
	for _, typ := range wireTypes {
		found := credentialFields(typ, typ.Name(), map[reflect.Type]bool{})
		assert.Empty(t, found, "%s has a credential-like field", typ.Name())
	}
}

// TestEveryExportedStructIsClassified fails when the package declares an exported struct that is neither a wire type
// nor a listed non-wire type, so a new DTO is checked the moment it is added.
func TestEveryExportedStructIsClassified(t *testing.T) {
	wire := map[string]bool{}
	for _, typ := range wireTypes {
		wire[typ.Name()] = true
	}
	var unclassified []string
	declared := map[string]bool{}
	for _, name := range exportedStructNames(t) {
		declared[name] = true
		if _, skip := nonWireTypes[name]; !wire[name] && !skip {
			unclassified = append(unclassified, name)
		}
	}
	assert.Empty(t, unclassified, "exported structs neither wire nor non-wire: add each to wireTypes or nonWireTypes")
	for name := range nonWireTypes {
		assert.True(t, declared[name], "%s is listed as non-wire but is not declared", name)
	}
}

// plantedDTO is a control: the walk must find each of its credential-like fields, whether the name is in the Go field or
// in the JSON tag, and at any depth.
type plantedDTO struct {
	Path   string
	Nested struct {
		Password string
	}
	Items []struct {
		AuthToken string
	}
	Ticket string `json:"api_key"`
}

// TestCredentialWalkFindsPlantedFields proves the walk would catch a credential field in a wire type.
func TestCredentialWalkFindsPlantedFields(t *testing.T) {
	found := credentialFields(reflect.TypeOf(plantedDTO{}), "planted", map[reflect.Type]bool{})
	assert.ElementsMatch(t, []string{"planted.Nested.Password", "planted.Items.AuthToken", "planted.Ticket"}, found)
}
