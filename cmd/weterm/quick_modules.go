package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"unicode/utf8"

	"github.com/evanw/esbuild/pkg/api"
)

// A graph belongs to one execution. esbuild can call its hooks concurrently.
type scriptGraph struct {
	mu           sync.Mutex
	body         string
	root         *os.Root
	edges        map[string][]string
	total, count int
}

const quickEntry = "<quick.js>"

// Only the worker-generated in-memory mapping may supply source locations.
// In particular, esbuild must not load maps from absolute file URLs.
var sourceMapDirective = regexp.MustCompile(`/[/*][#@]\s*sourceMappingURL=`)

func scriptContents(source string) (api.OnLoadResult, error) {
	if sourceMapDirective.MatchString(source) {
		return api.OnLoadResult{}, errors.New("不支持外部 sourceMappingURL 指令")
	}
	return api.OnLoadResult{Contents: &source, Loader: api.LoaderJS}, nil
}

func bundleQuick(body string) (string, []byte, error) {
	graph := &scriptGraph{body: body, edges: map[string][]string{}}
	defer func() {
		if graph.root != nil {
			graph.root.Close()
		}
	}()
	// All paths, including the entry point, stay in a custom namespace. Never
	// hand unresolved specifiers to the default filesystem or npm resolver.
	plugin := api.Plugin{Name: "scripts", Setup: func(b api.PluginBuild) {
		b.OnResolve(api.OnResolveOptions{Filter: ".*"}, graph.resolve)
		b.OnLoad(api.OnLoadOptions{Filter: ".*", Namespace: "scripts"}, graph.load)
	}}
	out := api.Build(api.BuildOptions{
		LogOverride: map[string]api.LogLevel{"unsupported-dynamic-import": api.LogLevelError, "unsupported-require-call": api.LogLevelError},
		EntryPoints: []string{quickEntry}, Plugins: []api.Plugin{plugin}, Bundle: true, Write: false,
		Outfile: "bundle.js", Format: api.FormatIIFE, Platform: api.PlatformNeutral, Target: api.ES2018,
		Sourcemap: api.SourceMapExternal, SourcesContent: api.SourcesContentExclude, LogLevel: api.LogLevelSilent, TsconfigRaw: "{}",
	})
	if len(out.Errors) > 0 {
		return "", nil, errors.New("SyntaxError: " + strings.Join(api.FormatMessages(out.Errors, api.FormatMessagesOptions{Kind: api.ErrorMessage}), "\n"))
	}
	var code string
	var mapping []byte
	for _, f := range out.OutputFiles {
		if strings.HasSuffix(f.Path, ".map") {
			mapping = f.Contents
		} else {
			code = string(f.Contents)
		}
	}
	if code == "" || len(mapping) == 0 {
		return "", nil, errors.New("脚本打包失败")
	}
	return code, mapping, nil
}

func (g *scriptGraph) reaches(from, to string, seen map[string]bool) bool {
	if from == to {
		return true
	}
	if seen[from] {
		return false
	}
	seen[from] = true
	for _, next := range g.edges[from] {
		if g.reaches(next, to, seen) {
			return true
		}
	}
	return false
}

func (g *scriptGraph) resolve(a api.OnResolveArgs) (api.OnResolveResult, error) {
	if a.Kind == api.ResolveEntryPoint {
		return api.OnResolveResult{Path: quickEntry, Namespace: "scripts"}, nil
	}
	var empty api.OnResolveResult
	spec := a.Path
	if a.Kind != api.ResolveJSImportStatement || !(strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")) || strings.ContainsAny(spec, `\:`) || !strings.HasSuffix(spec, ".js") {
		return empty, fmt.Errorf("仅允许静态导入脚本目录内的相对 .js 路径：%q", spec)
	}
	file := path.Join(path.Dir(a.Importer), spec)
	if !filepath.IsLocal(filepath.FromSlash(file)) || strings.HasPrefix(file, "/") {
		return empty, errors.New("不能导入 scripts 目录之外的文件")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.reaches(file, a.Importer, map[string]bool{}) {
		return empty, fmt.Errorf("循环依赖：%s → %s", a.Importer, file)
	}
	g.edges[a.Importer] = append(g.edges[a.Importer], file)
	return api.OnResolveResult{Path: file, Namespace: "scripts"}, nil
}

func (g *scriptGraph) load(a api.OnLoadArgs) (api.OnLoadResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if a.Path == quickEntry {
		return scriptContents(g.body)
	}
	g.count++
	if g.count > 128 {
		return api.OnLoadResult{}, errors.New("公共脚本超过 128 个")
	}
	if g.root == nil {
		dir, err := scriptDir()
		if err != nil {
			return api.OnLoadResult{}, err
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return api.OnLoadResult{}, err
		}
		if linkedScript(info) {
			return api.OnLoadResult{}, errors.New("脚本目录不能是链接")
		}
		g.root, err = os.OpenRoot(dir)
		if err != nil {
			return api.OnLoadResult{}, err
		}
	}
	source, err := readScript(g.root, a.Path, (1<<20)-g.total)
	if err != nil {
		return api.OnLoadResult{}, err
	}
	g.total += len(source)
	return scriptContents(source)
}

func linkedScript(info os.FileInfo) bool {
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return info.Mode()&os.ModeSymlink != 0 || (ok && data.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0)
}

func readScript(root *os.Root, name string, limit int) (string, error) {
	var rel string
	for _, part := range strings.Split(name, "/") {
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", errors.New("无效的脚本路径")
		}
		rel = filepath.Join(rel, part)
		info, err := root.Lstat(rel)
		if err != nil {
			return "", err
		}
		if linkedScript(info) {
			return "", errors.New("公共脚本路径不能包含链接")
		}
	}
	f, err := root.Open(rel)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("仅允许普通 JS 文件")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit || !utf8.Valid(data) {
		return "", errors.New("公共脚本必须为 UTF-8，合计最多 1 MiB")
	}
	return string(data), nil
}
