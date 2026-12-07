// Envtest-probe loads a recorded cluster into envtest and reads it back, to measure what
// a scenario test of Fleet Manager would pay and to find the recorded objects that do not
// load.
//
// It starts envtest (kube-apiserver and etcd, no controllers) with the recorded CRDs and
// creates every object of a snapshot, namespaces first. Where a recorded object has a
// status and its resource has a status subresource, the status is written right after
// the object is created. The namespaces envtest creates itself get the recorded labels
// and annotations written over theirs. A Secret recorded as PartialObjectMetadata is
// created as a Secret with the recorded metadata and no data.
//
// It then lists every resource of the snapshot cluster-wide and matches the listed items
// with the recorded ones by namespace and name, in any order. The comparison leaves out
// apiVersion, kind, and the metadata fields the API server sets (serverFields). A key
// that one side lacks differs from the same key set to null on the other, and numbers
// are compared as written, without a round trip through float64. The list times in the
// report are those the client observes, request and decoding included.
//
// Usage:
//
//	KUBEBUILDER_ASSETS=$(setup-envtest use 1.35.0 -p path) \
//	  go run ./research/envtest-probe -snapshot <data.json> -crds <customresourcedefinitions.json> \
//	  [-all-crds] [-service-cidr <cidr>] [-o <report.json>]
//
// The CRDs are the CustomResourceDefinitionList that research/test-cluster/capture.sh
// saves. Only the CRDs of resources the snapshot reads are installed, unless -all-crds
// is given.
//
// The snapshot is the format of research/rego-feasibility: a JSON object with a
// "kubernetes" map from "<group>/<version>/<resource>" to a read with "outcome" and
// "items", optionally wrapped in a "snapshot" key. Only reads with outcome "ok" are
// loaded. The report goes to the -o file as JSON and a summary to stdout.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/dynamic"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
)

type read struct {
	Outcome string           `json:"outcome"`
	Items   []map[string]any `json:"items"`
}

type snapshotFile struct {
	Snapshot   *snapshotFile   `json:"snapshot"`
	Kubernetes map[string]read `json:"kubernetes"`
}

// loadFailure is one recorded object that envtest refused, at creation or at the status write.
type loadFailure struct {
	Resource string `json:"resource"`
	Object   string `json:"object"`
	Stage    string `json:"stage"`
	Reason   string `json:"reason"`
	Message  string `json:"message"`
}

// comparison is the result of listing one resource and matching it with the recording.
type comparison struct {
	Resource string `json:"resource"`
	// Seconds is the time of the list call alone, as the client observes it.
	Seconds float64 `json:"seconds"`
	// ListError is set when the list call failed; the other fields are then empty.
	ListError string `json:"listError,omitempty"`
	Recorded  int    `json:"recorded"`
	Listed    int    `json:"listed"`
	// Missing are recorded objects the list does not return.
	Missing []string `json:"missing,omitempty"`
	// Extra are listed objects the recording does not have, such as the namespaces
	// envtest creates itself.
	Extra []string `json:"extra,omitempty"`
	// Different maps an object to the JSON paths where the listed object differs from
	// the recorded one.
	Different map[string][]string `json:"different,omitempty"`
}

type report struct {
	Snapshot          string        `json:"snapshot"`
	CRDFile           string        `json:"crdFile"`
	CRDs              int           `json:"crds"`
	ServiceCIDR       string        `json:"serviceCIDR,omitempty"`
	StartSeconds      float64       `json:"startSeconds"`
	LoadSeconds       float64       `json:"loadSeconds"`
	ListSeconds       float64       `json:"listSeconds"`
	SecondListSeconds float64       `json:"secondListSeconds"`
	StopSeconds       float64       `json:"stopSeconds"`
	Objects           int           `json:"objects"`
	Loaded            int           `json:"loaded"`
	Edited            int           `json:"edited"`
	StatusWritten     int           `json:"statusWritten"`
	Memory            []processRSS  `json:"memory"`
	Failures          []loadFailure `json:"failures"`
	Comparisons       []comparison  `json:"comparisons"`
}

func main() {
	snapshotPath := flag.String("snapshot", "", "snapshot JSON file")
	crdFile := flag.String("crds", "", "CustomResourceDefinitionList JSON file")
	allCRDs := flag.Bool("all-crds", false, "install every CRD of the file, not only those of the snapshot's resources")
	serviceCIDR := flag.String("service-cidr", "", "--service-cluster-ip-range of the API server; empty keeps envtest's default")
	out := flag.String("o", "", "write the report as JSON to this file")
	flag.Parse()
	if *snapshotPath == "" || *crdFile == "" {
		flag.Usage()
		os.Exit(1)
	}
	rep, err := run(*snapshotPath, *crdFile, *allCRDs, *serviceCIDR)
	if err != nil {
		fmt.Fprintln(os.Stderr, "envtest-probe:", err)
		os.Exit(1)
	}
	printSummary(rep)
	if *out != "" {
		data, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(*out, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "envtest-probe:", err)
			os.Exit(1)
		}
	}
}

func run(snapshotPath, crdFile string, allCRDs bool, serviceCIDR string) (*report, error) {
	reads, err := readSnapshot(snapshotPath)
	if err != nil {
		return nil, err
	}
	crds, err := readCRDs(crdFile, reads, allCRDs)
	if err != nil {
		return nil, err
	}
	rep := &report{Snapshot: snapshotPath, CRDFile: crdFile, CRDs: len(crds), ServiceCIDR: serviceCIDR}

	env := &envtest.Environment{CRDInstallOptions: envtest.CRDInstallOptions{CRDs: crds}}
	if serviceCIDR != "" {
		env.ControlPlane.GetAPIServer().Configure().Set("service-cluster-ip-range", serviceCIDR)
	}
	start := time.Now()
	cfg, err := env.Start()
	if err != nil {
		return nil, fmt.Errorf("start envtest: %w", err)
	}
	rep.StartSeconds = time.Since(start).Seconds()
	defer func() {
		stop := time.Now()
		_ = env.Stop()
		rep.StopSeconds = time.Since(stop).Seconds()
	}()

	client, err := dynamic.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	disco, err := discovery.NewDiscoveryClientForConfig(cfg)
	if err != nil {
		return nil, err
	}
	withStatus, err := statusSubresources(disco)
	if err != nil {
		return nil, err
	}

	ctx := context.Background()
	start = time.Now()
	load(ctx, client, reads, withStatus, rep)
	rep.LoadSeconds = time.Since(start).Seconds()

	for _, key := range sortedKeys(reads) {
		c := compare(ctx, client, key, reads[key].Items)
		rep.Comparisons = append(rep.Comparisons, c)
		rep.ListSeconds += c.Seconds
	}

	// A second pass over the same lists, timed the same way, to tell the cost of the
	// first read of a resource after the start from the cost of the reads after it.
	for _, key := range sortedKeys(reads) {
		start := time.Now()
		if _, err := client.Resource(gvr(key)).List(ctx, metav1.ListOptions{}); err != nil {
			return nil, fmt.Errorf("list %s again: %w", key, err)
		}
		rep.SecondListSeconds += time.Since(start).Seconds()
	}

	rep.Memory = controlPlaneRSS()
	return rep, nil
}

func readSnapshot(path string) (map[string]read, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f snapshotFile
	if err := decode(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if f.Snapshot != nil {
		f = *f.Snapshot
	}
	reads := map[string]read{}
	for key, r := range f.Kubernetes {
		if r.Outcome == "ok" {
			reads[key] = r
		}
	}
	return reads, nil
}

// readCRDs returns the CRDs of a CustomResourceDefinitionList file, without the fields
// the API server sets. Unless all is true, it keeps only the CRDs that serve a resource
// the snapshot reads.
func readCRDs(path string, reads map[string]read, all bool) ([]*apiextensionsv1.CustomResourceDefinition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var list apiextensionsv1.CustomResourceDefinitionList
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var out []*apiextensionsv1.CustomResourceDefinition
	for i := range list.Items {
		crd := &list.Items[i]
		if !all && !readsAny(crd, reads) {
			continue
		}
		crd.ObjectMeta = metav1.ObjectMeta{Name: crd.Name, Labels: crd.Labels, Annotations: crd.Annotations}
		crd.Status = apiextensionsv1.CustomResourceDefinitionStatus{}
		out = append(out, crd)
	}
	return out, nil
}

func readsAny(crd *apiextensionsv1.CustomResourceDefinition, reads map[string]read) bool {
	for _, v := range crd.Spec.Versions {
		if _, ok := reads[crd.Spec.Group+"/"+v.Name+"/"+crd.Spec.Names.Plural]; ok {
			return true
		}
	}
	return false
}

// gvr parses a snapshot key, "<group>/<version>/<resource>" or "<version>/<resource>".
func gvr(key string) schema.GroupVersionResource {
	parts := strings.Split(key, "/")
	if len(parts) == 2 {
		return schema.GroupVersionResource{Version: parts[0], Resource: parts[1]}
	}
	return schema.GroupVersionResource{Group: parts[0], Version: parts[1], Resource: parts[2]}
}

// statusSubresources returns the snapshot keys of every served resource that has a
// status subresource.
func statusSubresources(disco discovery.DiscoveryInterface) (map[string]bool, error) {
	_, lists, err := disco.ServerGroupsAndResources()
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, list := range lists {
		for _, r := range list.APIResources {
			if base, sub, ok := strings.Cut(r.Name, "/"); ok && sub == "status" {
				out[list.GroupVersion+"/"+base] = true
			}
		}
	}
	return out, nil
}

// serverFields are the metadata fields the API server sets on its own; a recorded value
// is dropped before the object is created and left out of the comparison.
var serverFields = []string{"uid", "resourceVersion", "creationTimestamp", "generation", "managedFields", "selfLink", "deletionTimestamp"}

func clean(item map[string]any) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{Object: deepCopy(item)}
	for _, f := range serverFields {
		unstructured.RemoveNestedField(obj.Object, "metadata", f)
	}
	return obj
}

// comparable drops apiVersion and kind as well: a list of a built-in resource carries
// them on the list only, and the dynamic client copies them onto every item.
func comparable(item map[string]any) map[string]any {
	obj := clean(item).Object
	delete(obj, "apiVersion")
	delete(obj, "kind")
	return obj
}

// creatable returns the object to create for a recorded item. A Secret is recorded as
// PartialObjectMetadata, which the API server does not accept, so it becomes a Secret
// with the recorded metadata and no data; the report counts these as edits.
func creatable(key string, item map[string]any) (*unstructured.Unstructured, bool) {
	obj := clean(item)
	if key == "v1/secrets" && obj.GetKind() == "PartialObjectMetadata" {
		obj.SetAPIVersion("v1")
		obj.SetKind("Secret")
		return obj, true
	}
	return obj, false
}

// deepCopy copies a JSON object and turns every number in it into a json.Number, so that
// a recorded object and a listed one compare equal whichever decoder produced them.
func deepCopy(m map[string]any) map[string]any {
	data, _ := json.Marshal(m)
	var out map[string]any
	_ = decode(data, &out)
	return out
}

// decode is json.Unmarshal that keeps numbers as json.Number, since an integer above
// 2^53 does not survive float64.
func decode(data []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	return d.Decode(v)
}

func objectName(item map[string]any) string {
	md, _ := item["metadata"].(map[string]any)
	ns, _ := md["namespace"].(string)
	name, _ := md["name"].(string)
	if ns == "" {
		return name
	}
	return ns + "/" + name
}

func load(ctx context.Context, client dynamic.Interface, reads map[string]read, withStatus map[string]bool, rep *report) {
	// Namespaces first, so that the namespaced objects have somewhere to go.
	keys := sortedKeys(reads)
	sort.SliceStable(keys, func(i, j int) bool { return keys[i] == "v1/namespaces" && keys[j] != "v1/namespaces" })
	for _, key := range keys {
		res := gvr(key)
		for _, item := range reads[key].Items {
			rep.Objects++
			obj, edited := creatable(key, item)
			if edited {
				rep.Edited++
			}
			var ri dynamic.ResourceInterface = client.Resource(res)
			if ns := obj.GetNamespace(); ns != "" {
				ri = client.Resource(res).Namespace(ns)
			}
			created, err := ri.Create(ctx, obj, metav1.CreateOptions{})
			if apierrors.IsAlreadyExists(err) && key == "v1/namespaces" {
				// envtest creates default, kube-system, kube-public, and kube-node-lease;
				// the recorded labels and annotations are written over them.
				created, err = ri.Get(ctx, obj.GetName(), metav1.GetOptions{})
				if err == nil {
					created.SetLabels(obj.GetLabels())
					created.SetAnnotations(obj.GetAnnotations())
					created, err = ri.Update(ctx, created, metav1.UpdateOptions{})
				}
			}
			if err != nil {
				rep.Failures = append(rep.Failures, failure(key, item, "create", err))
				continue
			}
			rep.Loaded++
			status, hasStatus := item["status"]
			if !hasStatus || !withStatus[key] {
				continue
			}
			created.Object["status"] = status
			if _, err := ri.UpdateStatus(ctx, created, metav1.UpdateOptions{}); err != nil {
				rep.Failures = append(rep.Failures, failure(key, item, "status", err))
				continue
			}
			rep.StatusWritten++
		}
	}
}

func failure(key string, item map[string]any, stage string, err error) loadFailure {
	f := loadFailure{Resource: key, Object: objectName(item), Stage: stage, Message: err.Error()}
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		f.Reason = string(status.Status().Reason)
	}
	return f
}

func compare(ctx context.Context, client dynamic.Interface, key string, recorded []map[string]any) comparison {
	c := comparison{Resource: key, Recorded: len(recorded), Different: map[string][]string{}}
	start := time.Now()
	list, err := client.Resource(gvr(key)).List(ctx, metav1.ListOptions{})
	c.Seconds = time.Since(start).Seconds()
	if err != nil {
		c.ListError = err.Error()
		return c
	}
	c.Listed = len(list.Items)
	listed := map[string]map[string]any{}
	for _, item := range list.Items {
		listed[objectName(item.Object)] = comparable(item.Object)
	}
	seen := map[string]bool{}
	for _, item := range recorded {
		name := objectName(item)
		seen[name] = true
		got, ok := listed[name]
		if !ok {
			c.Missing = append(c.Missing, name)
			continue
		}
		if paths := diff("", comparable(item), got); len(paths) > 0 {
			c.Different[name] = paths
		}
	}
	for name := range listed {
		if !seen[name] {
			c.Extra = append(c.Extra, name)
		}
	}
	sort.Strings(c.Extra)
	return c
}

// diff returns the JSON paths where a and b differ. A key that only one side has is a
// difference, even where the other side sets it to null.
func diff(path string, a, b any) []string {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		var out []string
		for _, k := range unionKeys(am, bm) {
			av, inA := am[k]
			bv, inB := bm[k]
			if inA != inB {
				out = append(out, path+"."+k)
				continue
			}
			out = append(out, diff(path+"."+k, av, bv)...)
		}
		return out
	}
	as, aok := a.([]any)
	bs, bok := b.([]any)
	if aok && bok && len(as) == len(bs) {
		var out []string
		for i := range as {
			out = append(out, diff(path+"["+strconv.Itoa(i)+"]", as[i], bs[i])...)
		}
		return out
	}
	if reflect.DeepEqual(a, b) {
		return nil
	}
	return []string{path}
}

func unionKeys(a, b map[string]any) []string {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func printSummary(rep *report) {
	fmt.Printf("CRDs %d, start %.1fs, load %.1fs, list %.2fs, list again %.2fs, stop %.1fs\n",
		rep.CRDs, rep.StartSeconds, rep.LoadSeconds, rep.ListSeconds, rep.SecondListSeconds, rep.StopSeconds)
	fmt.Printf("objects %d, loaded %d (edited %d), status written %d, failures %d\n",
		rep.Objects, rep.Loaded, rep.Edited, rep.StatusWritten, len(rep.Failures))
	for _, m := range rep.Memory {
		fmt.Printf("  %-15s pid %-7d RSS %6.0f MiB, peak %6.0f MiB\n", m.Command, m.PID, m.RSSMiB, m.PeakMiB)
	}
	for _, f := range rep.Failures {
		fmt.Printf("  FAIL %s %s %s: %s %s\n", f.Stage, f.Resource, f.Object, f.Reason, f.Message)
	}
	for _, c := range rep.Comparisons {
		if c.ListError != "" {
			fmt.Printf("%-55s list failed: %s\n", c.Resource, c.ListError)
			continue
		}
		fmt.Printf("%-55s %6.2fs recorded %3d listed %3d missing %d extra %d different %d\n",
			c.Resource, c.Seconds, c.Recorded, c.Listed, len(c.Missing), len(c.Extra), len(c.Different))
		for _, name := range sortedKeys(c.Different) {
			fmt.Printf("    %s: %s\n", name, strings.Join(c.Different[name], ", "))
		}
		if len(c.Extra) > 0 {
			fmt.Printf("    extra: %s\n", strings.Join(c.Extra, ", "))
		}
	}
}
