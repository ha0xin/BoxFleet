package pathresolve

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/haoxin/boxfleet/internal/server/db"
)

type ResolvedPath struct {
	Path       db.Path
	Name       string
	Endpoint   db.Endpoint
	Proxy      db.Proxy
	Host       db.NodeHost
	Credential db.ProxyCredential
	Dialer     *ResolvedPath
}

type Result struct {
	Selectable []*ResolvedPath
	Ordered    []*ResolvedPath
}

func ForUser(ctx context.Context, store *db.DB, userName string) (Result, error) {
	user, err := store.GetProxyUser(ctx, userName)
	if err != nil {
		return Result{}, err
	}
	if user.Status != "active" {
		return Result{}, fmt.Errorf("user %q is %s", user.Name, user.Status)
	}
	accesses, err := store.ListActivePathAccessesByUser(ctx, user.Name)
	if err != nil {
		return Result{}, err
	}
	if len(accesses) == 0 {
		return Result{Selectable: []*ResolvedPath{}, Ordered: []*ResolvedPath{}}, nil
	}

	paths, err := store.ListPaths(ctx)
	if err != nil {
		return Result{}, err
	}
	endpoints, err := store.ListEndpoints(ctx)
	if err != nil {
		return Result{}, err
	}
	proxies, err := store.ListProxies(ctx, "")
	if err != nil {
		return Result{}, err
	}
	nodes, err := store.ListNodes(ctx)
	if err != nil {
		return Result{}, err
	}
	bindings, err := store.ListUserNodeBindings(ctx, user.Name)
	if err != nil {
		return Result{}, err
	}
	credentialByProxyID, err := store.ListAuthorizedProxyCredentialsByUserID(ctx, user.ID)
	if err != nil {
		return Result{}, err
	}

	pathByID := make(map[string]db.Path, len(paths))
	for _, p := range paths {
		pathByID[p.ID] = p
	}
	endpointByID := make(map[string]db.Endpoint, len(endpoints))
	for _, ep := range endpoints {
		endpointByID[ep.ID] = ep
	}
	proxyByID := make(map[string]db.Proxy, len(proxies))
	for _, p := range proxies {
		proxyByID[p.ID] = p
	}
	nodeByID := make(map[string]db.Node, len(nodes))
	for _, n := range nodes {
		nodeByID[n.ID] = n
	}
	bindingByNodeID := make(map[string]db.UserNodeBinding, len(bindings))
	for _, b := range bindings {
		bindingByNodeID[b.NodeID] = b
	}

	cache := make(map[string]*ResolvedPath)
	visiting := make(map[string]bool)
	var resolve func(string, int) (*ResolvedPath, error)
	resolve = func(pathID string, depth int) (*ResolvedPath, error) {
		if cached := cache[pathID]; cached != nil {
			return cached, nil
		}
		if visiting[pathID] {
			return nil, fmt.Errorf("dialer path cycle includes %q", pathID)
		}
		if depth > db.MaxDialerPathDepth {
			return nil, fmt.Errorf("dialer path depth exceeds %d", db.MaxDialerPathDepth)
		}
		visiting[pathID] = true
		defer delete(visiting, pathID)

		path, ok := pathByID[pathID]
		if !ok {
			return nil, fmt.Errorf("path %q not found", pathID)
		}
		if !path.Enabled {
			return nil, fmt.Errorf("path %q is disabled", path.Name)
		}
		endpoint, ok := endpointByID[path.EndpointID]
		if !ok {
			return nil, fmt.Errorf("endpoint %q not found", path.EndpointID)
		}
		if !endpoint.Enabled {
			return nil, fmt.Errorf("endpoint %q is disabled", endpoint.ID)
		}
		proxy, ok := proxyByID[endpoint.ProxyID]
		if !ok {
			return nil, fmt.Errorf("proxy %q not found", endpoint.ProxyID)
		}
		if !proxy.Enabled {
			return nil, fmt.Errorf("proxy %q is disabled", proxy.Name)
		}
		node, ok := nodeByID[proxy.NodeID]
		if !ok {
			return nil, fmt.Errorf("node %q not found", proxy.NodeName)
		}
		if node.Status != "active" {
			return nil, fmt.Errorf("node %q is %s", node.Name, node.Status)
		}
		var host db.NodeHost
		hostFound := false
		for _, candidate := range node.Hosts {
			if candidate.ID == endpoint.HostID {
				if !candidate.Selected {
					return nil, fmt.Errorf("host %q on node %q is not selected", candidate.ID, node.Name)
				}
				host = candidate
				hostFound = true
				break
			}
		}
		if !hostFound {
			return nil, fmt.Errorf("host %q does not belong to proxy %q's node %q", endpoint.HostID, proxy.Name, node.Name)
		}
		binding, ok := bindingByNodeID[node.ID]
		if !ok {
			return nil, fmt.Errorf("binding for user %q on node %q not found", user.Name, node.Name)
		}
		if !binding.Enabled {
			return nil, fmt.Errorf("binding for user %q on node %q is disabled", user.Name, node.Name)
		}
		credential, ok := credentialByProxyID[proxy.ID]
		if !ok {
			return nil, fmt.Errorf("credential for user %q on proxy %q not found", user.Name, proxy.Name)
		}
		if !credential.Enabled || credential.DeletedAt.Valid {
			return nil, fmt.Errorf("credential for user %q on proxy %q is disabled", user.Name, proxy.Name)
		}
		name := path.DisplayName
		if name == "" {
			name = proxy.Name + " · " + path.Name
		}
		resolved := &ResolvedPath{
			Path: path, Name: name, Endpoint: endpoint, Proxy: proxy,
			Host: host, Credential: credential,
		}
		if path.DialerPathID.Valid {
			resolved.Dialer, err = resolve(path.DialerPathID.String, depth+1)
			if err != nil {
				return nil, fmt.Errorf("resolve dialer for path %q: %w", path.Name, err)
			}
		}
		cache[pathID] = resolved
		return resolved, nil
	}

	selectable := make([]*ResolvedPath, 0, len(accesses))
	for _, access := range accesses {
		path, err := resolve(access.PathID, 1)
		if err != nil {
			// Runtime state can invalidate one granted Path (disabled credential,
			// host, proxy, or dependency). Omit that Path rather than taking down
			// the user's entire subscription; resolution still fails closed because
			// it never degrades a chain to direct.
			continue
		}
		if path.Path.Visibility == db.PathVisibilitySelectable {
			selectable = append(selectable, path)
		}
	}
	slices.SortStableFunc(selectable, func(a, b *ResolvedPath) int {
		return cmp.Or(
			cmp.Compare(a.Path.SortOrder, b.Path.SortOrder),
			cmp.Compare(a.Name, b.Name),
		)
	})

	ordered := make([]*ResolvedPath, 0, len(cache))
	emitted := make(map[string]bool, len(cache))
	var emit func(*ResolvedPath)
	emit = func(path *ResolvedPath) {
		if path == nil || emitted[path.Path.ID] {
			return
		}
		emit(path.Dialer)
		emitted[path.Path.ID] = true
		ordered = append(ordered, path)
	}
	for _, path := range selectable {
		emit(path)
	}
	seenNames := make(map[string]string, len(ordered))
	for _, path := range ordered {
		if previous, exists := seenNames[path.Name]; exists {
			return Result{}, fmt.Errorf("Mihomo profile name %q conflicts between %s and %s", path.Name, previous, path.Path.ID)
		}
		seenNames[path.Name] = path.Path.ID
	}
	return Result{Selectable: selectable, Ordered: ordered}, nil
}
