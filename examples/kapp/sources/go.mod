// The upstream sources cloned by the kapp examples. This module is only used
// at generation time, so the dies do not depend on kapp-controller.
module reconciler.io/dies/examples/kapp/sources

go 1.27.0

// unreleased: built of the modules beside it, as go.work builds them,
// so that it builds without the workspace too
replace (
	reconciler.io/dies/apis/v2 => ../../../apis
	reconciler.io/dies/client/v2 => ../../../client
	reconciler.io/dies/examples => ../../../examples
	reconciler.io/dies/v2 => ../../..
)

require (
	carvel.dev/kapp-controller v0.60.10
	carvel.dev/vendir v0.46.2
	k8s.io/apimachinery v0.38.0
	reconciler.io/dies/examples v0.0.0
)

require (
	github.com/davecgh/go-spew v1.1.2-0.20180830191138-d8f796af33cc // indirect
	github.com/fxamacker/cbor/v2 v2.9.4 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-openapi/jsonpointer v1.0.2 // indirect
	github.com/go-openapi/jsonreference v1.0.2 // indirect
	github.com/gogo/protobuf v1.3.2 // indirect
	github.com/google/gnostic-models v0.7.1 // indirect
	github.com/x448/float16 v0.8.4 // indirect
	go.yaml.in/yaml/v2 v2.4.4 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	gopkg.in/inf.v0 v0.9.1 // indirect
	k8s.io/api v0.38.0 // indirect
	k8s.io/klog/v2 v2.140.0 // indirect
	k8s.io/kube-openapi v0.0.0-20261014044854-ca3452a79603 // indirect
	k8s.io/utils v0.0.0-20260626114624-be93311217bd // indirect
	reconciler.io/dies/apis/v2 v2.38.0 // indirect
	reconciler.io/dies/v2 v2.38.0 // indirect
	sigs.k8s.io/json v0.0.0-20250730193827-2d320260d730 // indirect
	sigs.k8s.io/randfill v1.0.0 // indirect
	sigs.k8s.io/structured-merge-diff/v7 v7.0.1 // indirect
	sigs.k8s.io/yaml v1.6.0 // indirect
)
