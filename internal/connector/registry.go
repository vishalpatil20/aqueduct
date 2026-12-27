package connector

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
)

// Factory constructs a Connector instance for a configured source.
type Factory func(spec SourceSpec, httpClient *http.Client) (Connector, error)

var (
	mu        sync.RWMutex
	factories = map[string]Factory{}
)

// Register registers a connector factory under name. Connectors normally call
// this from their package init function.
func Register(name string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if name == "" {
		panic("connector: empty name")
	}
	if f == nil {
		panic("connector: nil factory for " + name)
	}
	factories[name] = f
}

// New instantiates a registered connector by name.
func New(name string, spec SourceSpec, httpClient *http.Client) (Connector, error) {
	mu.RLock()
	f, ok := factories[name]
	mu.RUnlock()
	if !ok {
		return nil, &Error{
			Kind:    ErrKindBadConfig,
			Message: fmt.Sprintf("unknown connector %q", name),
		}
	}
	return f(spec, httpClient)
}

// Names returns all registered connector names in sorted order.
func Names() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(factories))
	for k := range factories {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
