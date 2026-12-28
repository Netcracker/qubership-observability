// Package evaluate runs the rules of a Fleet Manager catalog on a Kubernetes snapshot.
package evaluate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"
	"github.com/open-policy-agent/opa/v1/topdown"

	"github.com/Netcracker/qubership-observability/fleet-manager/internal/catalog"
	"github.com/Netcracker/qubership-observability/fleet-manager/internal/snapshot"
)

const (
	evaluationTimeout = 25 * time.Second
	checkTimeout      = 10 * time.Second
)

// Evaluator holds the compiled rule pack and can run it on multiple snapshots.
type Evaluator struct {
	catalog *catalog.Catalog
	checks  []check
	logger  *slog.Logger
}

type check struct {
	id       string
	file     string
	scope    string
	needs    []snapshot.Need
	statuses map[string]string
	query    rego.PreparedEvalQuery
}

// Defect records why the evaluator had to supply a limitation.
type Defect struct {
	CheckID string
	Rule    string
	Reason  string
}

// Load builds the catalog and prepares the checks from a filesystem rooted at rules/.
// Each check must describe the fallback value "unknown" with status "limitation".
// Pass a nil logger to receive defects only through [Evaluator.Run].
func Load(ctx context.Context, files fs.FS, identity catalog.Identity, logger *slog.Logger) (*Evaluator, error) {
	pack, err := catalog.Build(files, identity)
	if err != nil {
		return nil, err
	}
	modules, err := loadModules(files)
	if err != nil {
		return nil, err
	}

	capabilities := ast.CapabilitiesForThisVersion()
	capabilities.Builtins = slices.DeleteFunc(capabilities.Builtins, func(builtin *ast.Builtin) bool {
		return builtin.Nondeterministic
	})
	compiler := ast.NewCompiler().WithCapabilities(capabilities)
	compiler.Compile(modules)
	if compiler.Failed() {
		return nil, compiler.Errors
	}

	e := &Evaluator{catalog: pack, logger: logger}
	for _, spec := range pack.Checks {
		statuses := make(map[string]string, len(spec.Values))
		for _, value := range spec.Values {
			statuses[value.Value] = value.Status
		}
		if statuses[unknownValue] != limitationStatus {
			return nil, fmt.Errorf("check %s must describe value %q with status %q", spec.ID, unknownValue, limitationStatus)
		}

		module := modules[spec.Rule.File]
		if module == nil {
			return nil, fmt.Errorf("%s: check rule module is missing", spec.Rule.File)
		}
		pkg := "data." + strings.ReplaceAll(path.Dir(spec.Rule.File), "/", ".")
		if got := module.Package.Path.String(); got != pkg {
			return nil, fmt.Errorf("%s: package is %s, want %s", spec.Rule.File, got, pkg)
		}
		needs, err := snapshot.ParseNeeds(module)
		if err != nil {
			return nil, err
		}
		query, err := rego.New(rego.Compiler(compiler), rego.Query(pkg+".result"),
			rego.StrictBuiltinErrors(true)).PrepareForEval(ctx)
		if err != nil {
			return nil, fmt.Errorf("prepare check %s: %w", spec.ID, err)
		}
		e.checks = append(e.checks, check{spec.ID, spec.Rule.File, spec.Scope, needs, statuses, query})
	}
	return e, nil
}

func loadModules(files fs.FS) (map[string]*ast.Module, error) {
	modules := make(map[string]*ast.Module)
	err := fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && entry.Name() == "testdata" {
			return fs.SkipDir
		}
		if entry.IsDir() || !strings.HasSuffix(file, ".rego") || strings.HasSuffix(file, "_test.rego") {
			return nil
		}
		source, err := fs.ReadFile(files, file)
		if err != nil {
			return err
		}
		module, err := ast.ParseModuleWithOpts(file, string(source), ast.ParserOptions{
			RegoVersion: ast.RegoV1, ProcessAnnotation: true,
		})
		if err != nil {
			return err
		}
		modules[file] = module
		return nil
	})
	return modules, err
}

// Catalog returns the catalog built from the same rule pack as the evaluator.
// Treat the returned catalog as read-only.
func (e *Evaluator) Catalog() *catalog.Catalog {
	return e.catalog
}

// Needs returns a copy of each check's declared reads, keyed by catalog check ID.
func (e *Evaluator) Needs() map[string][]snapshot.Need {
	needs := make(map[string][]snapshot.Need, len(e.checks))
	for _, check := range e.checks {
		needs[check.id] = slices.Clone(check.needs)
	}
	return needs
}

// Run evaluates every check with a shared deadline of 25 seconds and up to 10 seconds per check.
// The caller's deadline can shorten either limit. Each check has a result even when evaluation
// fails or the context expires. At most one defect is returned per check, in catalog order.
func (e *Evaluator) Run(ctx context.Context, snap snapshot.Snapshot) (map[string]Result, []Defect) {
	return e.run(ctx, snap, evaluationTimeout, checkTimeout, snapshot.View)
}

// ReadChanges reuses the converted inputs of a baseline evaluation for successive read changes.
// The baseline snapshot and any values shared with it must be treated as read-only.
type ReadChanges struct {
	evaluator *Evaluator
	inputs    evaluationInputs
}

// RunWithReadChanges evaluates the baseline and prepares its inputs for read-change evaluations.
func (e *Evaluator) RunWithReadChanges(ctx context.Context, snap snapshot.Snapshot) (map[string]Result, []Defect, ReadChanges) {
	changes := ReadChanges{evaluator: e, inputs: newEvaluationInputs()}
	results, defects := e.runChecks(ctx, snap, e.checks, evaluationTimeout, checkTimeout, snapshot.View, &changes.inputs)
	maps.DeleteFunc(changes.inputs.reads, func(_ readKey, read *inputRead) bool { return read.raw != nil })
	return results, defects, changes
}

// RunForKubernetesReadChange evaluates the checks that declare resource. Only that Kubernetes
// entry may differ from the baseline. A changed anchor also invalidates its dependent reads.
func (c ReadChanges) RunForKubernetesReadChange(ctx context.Context, snap snapshot.Snapshot, resource string) (map[string]Result, []Defect) {
	affected := slices.DeleteFunc(slices.Clone(c.evaluator.checks), func(c check) bool {
		return !slices.ContainsFunc(c.needs, func(need snapshot.Need) bool {
			return need.Derived == nil && need.Resource == resource
		})
	})
	inputs := c.inputs
	inputs.reads = maps.Clone(inputs.reads)
	maps.DeleteFunc(inputs.reads, func(key readKey, _ *inputRead) bool {
		return key.resource == resource || key.scope.Anchor == resource
	})
	return c.evaluator.runChecks(ctx, snap, affected, evaluationTimeout, checkTimeout, snapshot.View, &inputs)
}

// RunForDerivedReadChange evaluates checks that can see the change to an existing derived read.
// Only the value of the given derived entry may differ from the baseline.
func (c ReadChanges) RunForDerivedReadChange(ctx context.Context, snap snapshot.Snapshot, resource string) (map[string]Result, []Defect) {
	checks := c.evaluator.checks
	inputs := c.inputs
	inputs.reads = maps.Clone(inputs.reads)
	delete(inputs.reads, readKey{resource: resource})
	if legacyDerivedRead(resource) {
		inputs.derived = inputRead{}
	} else {
		checks = slices.DeleteFunc(slices.Clone(checks), func(c check) bool {
			return !slices.ContainsFunc(c.needs, func(need snapshot.Need) bool {
				return need.Derived != nil && need.Resource == resource
			})
		})
	}
	return c.evaluator.runChecks(ctx, snap, checks, evaluationTimeout, checkTimeout, snapshot.View, &inputs)
}

// RunTraced evaluates the checks with the same limits as Run and traces their Rego queries.
func (e *Evaluator) RunTraced(ctx context.Context, snap snapshot.Snapshot, tracer topdown.QueryTracer) (map[string]Result, []Defect) {
	return e.run(ctx, snap, evaluationTimeout, checkTimeout, snapshot.View, rego.EvalQueryTracer(tracer))
}

func (e *Evaluator) run(ctx context.Context, snap snapshot.Snapshot, total, perCheck time.Duration, view snapshotView, options ...rego.EvalOption) (map[string]Result, []Defect) {
	inputs := newEvaluationInputs()
	return e.runChecks(ctx, snap, e.checks, total, perCheck, view, &inputs, options...)
}

func (e *Evaluator) runChecks(ctx context.Context, snap snapshot.Snapshot, checks []check, total, perCheck time.Duration, view snapshotView, inputs *evaluationInputs, options ...rego.EvalOption) (map[string]Result, []Defect) {
	deadline, cancel := context.WithTimeout(ctx, total)
	defer cancel()

	results := make(map[string]Result, len(checks))
	var defects []Defect
	for _, check := range checks {
		var result Result
		var reason string
		if err := deadline.Err(); err != nil {
			result, reason = limitation(contextReason(err))
		} else {
			checkCtx, cancelCheck := context.WithTimeout(deadline, perCheck)
			result, reason = check.evaluate(checkCtx, snap, inputs.reads, &inputs.derived, view, options...)
			cancelCheck()
		}
		results[check.id] = result
		if reason != "" {
			defects = append(defects, Defect{check.id, check.file, reason})
			if e.logger != nil {
				e.logger.WarnContext(ctx, "Rule defect",
					"cluster", snap.Cluster, "check_id", check.id, "rule", check.file, "reason", reason)
			}
		}
	}
	return results, defects
}

type evaluationInputs struct {
	reads   map[readKey]*inputRead
	derived inputRead
}

func newEvaluationInputs() evaluationInputs {
	return evaluationInputs{reads: make(map[readKey]*inputRead)}
}

type readKey struct {
	resource string
	scope    snapshot.Scope
}

type inputRead struct {
	raw     map[string]any
	value   *ast.Term
	outcome snapshot.Outcome
	err     error
}

func legacyDerivedRead(key string) bool {
	switch key {
	case snapshot.ScrapeJobs, snapshot.LoggingConfig, snapshot.LoggingForwarderConfig, snapshot.ProfilingConfigs, snapshot.ConsulMonitorSecrets:
		return false
	default:
		return true
	}
}

type snapshotView func([]snapshot.Need, snapshot.Snapshot) map[string]any

func (c check) evaluate(ctx context.Context, snap snapshot.Snapshot, cache map[readKey]*inputRead, derived *inputRead, view snapshotView, options ...rego.EvalOption) (Result, string) {
	if err := ctx.Err(); err != nil {
		return limitation(contextReason(err))
	}
	input := ast.NewObjectWithCapacity(len(c.needs))
	outcomes := make(map[string]snapshot.Outcome, len(c.needs))
	for _, need := range c.needs {
		if err := ctx.Err(); err != nil {
			return limitation(contextReason(err))
		}
		key := readKey{resource: need.Resource, scope: need.Scope}
		read, found := cache[key]
		if !found {
			raw := view([]snapshot.Need{need}, snap)[need.Resource].(map[string]any)
			read = &inputRead{raw: raw, outcome: snapshot.Outcome(raw["outcome"].(string))}
			cache[key] = read
			if err := ctx.Err(); err != nil {
				return limitation(contextReason(err))
			}
		}
		if read.raw != nil {
			parsed, err := ast.InterfaceToValue(read.raw)
			read.raw, read.err = nil, err
			if err == nil {
				read.value = ast.NewTerm(parsed)
			}
			if err := ctx.Err(); err != nil {
				return limitation(contextReason(err))
			}
		}
		if read.err != nil {
			return limitation(fmt.Sprintf("Cannot convert the read of %s to Rego input", need.Resource))
		}
		input.Insert(ast.StringTerm(need.Resource), read.value)
		outcomes[need.Resource] = read.outcome
	}
	parsedInput := ast.NewObject(
		[2]*ast.Term{ast.StringTerm("cluster"), ast.StringTerm(snap.Cluster)},
		[2]*ast.Term{ast.StringTerm("kubernetes"), ast.NewTerm(input)},
	)
	if snap.ObservedAt != nil {
		parsedInput.Insert(ast.StringTerm("observedAt"), ast.StringTerm(snap.ObservedAt.Format(time.RFC3339Nano)))
	}
	if len(snap.Derived) > 0 {
		if derived.value == nil && derived.err == nil {
			legacy := maps.Clone(snap.Derived)
			maps.DeleteFunc(legacy, func(key string, _ snapshot.Read) bool { return !legacyDerivedRead(key) })
			value, err := ast.InterfaceToValue(legacy)
			derived.err = err
			if err == nil {
				derived.value = ast.NewTerm(value)
			}
		}
		if derived.err != nil {
			return limitation("Cannot convert derived facts to Rego input")
		}
		parsedInput.Insert(ast.StringTerm("derived"), derived.value)
	}
	if err := ctx.Err(); err != nil {
		return limitation(contextReason(err))
	}
	result, err := c.query.Eval(ctx, append([]rego.EvalOption{rego.EvalParsedInput(parsedInput)}, options...)...)
	if err := ctx.Err(); err != nil {
		return limitation(contextReason(err))
	}
	switch {
	case err != nil:
		return limitation(queryErrorReason(err))
	case len(result) != 1 || len(result[0].Expressions) != 1:
		return limitation("Rule did not return one defined result")
	}
	enforced, defect := c.enforce(ctx, result[0].Expressions[0].Value, outcomes)
	if err := ctx.Err(); err != nil {
		return limitation(contextReason(err))
	}
	return enforced, defect
}

func contextReason(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "Rule evaluation timed out"
	}
	return "Rule evaluation was canceled"
}

func queryErrorReason(err error) string {
	var evaluation *topdown.Error
	if errors.As(err, &evaluation) {
		if evaluation.Location != nil {
			return fmt.Sprintf("Rule evaluation failed (%s at %s:%d)",
				evaluation.Code, evaluation.Location.File, evaluation.Location.Row)
		}
		return fmt.Sprintf("Rule evaluation failed (%s)", evaluation.Code)
	}
	return "Rule evaluation failed"
}
