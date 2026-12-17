package pkg

import (
	"fmt"

	"github.com/wkqco33/package_manager/internal/version"
)

// MetadataFetcher is the minimal dependency needed to query package metadata.
// Separating it from RegistryFetcher, which also downloads, lets dependency
// resolution be tested independently.
type MetadataFetcher interface {
	GetMetadata(pkgName string) (*Package, error)
}

// ResolveDependencies returns packages in dependency install order using depth
// first search and topological sort. Each package appears in the result once.
func ResolveDependencies(pkgNames []string, fetcher MetadataFetcher) ([]*Package, error) {
	resolved := make([]*Package, 0, len(pkgNames))
	visited := make(map[string]bool)
	visiting := make(map[string]bool)

	var visit func(string, string) error
	visit = func(name, constraint string) error {
		if visiting[name] {
			return fmt.Errorf("circular dependency detected: %s", name)
		}
		if visited[name] {
			return nil
		}
		if name == "" {
			return fmt.Errorf("package name is empty")
		}

		visiting[name] = true
		p, err := fetcher.GetMetadata(name)
		if err != nil {
			return err
		}
		if p == nil {
			return fmt.Errorf("metadata for %s is nil", name)
		}
		if constraint != "" && !version.Satisfies(p.Version, constraint) {
			return fmt.Errorf("%s version %s does not satisfy %s", name, p.Version, constraint)
		}

		dependencies := append([]string(nil), p.Dependencies...)
		seenDependencies := make(map[string]bool, len(dependencies))
		for _, dependency := range dependencies {
			seenDependencies[dependency] = true
		}
		for dependency := range p.DependencyConstraints {
			if !seenDependencies[dependency] {
				dependencies = append(dependencies, dependency)
			}
		}
		for _, dependency := range dependencies {
			if err := visit(dependency, p.DependencyConstraints[dependency]); err != nil {
				return err
			}
		}

		delete(visiting, name)
		visited[name] = true
		resolved = append(resolved, p)
		return nil
	}

	for _, name := range pkgNames {
		if err := visit(name, ""); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}
