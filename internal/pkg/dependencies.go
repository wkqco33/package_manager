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
// Specs may pin a version ("owner/repo@v1.2.3"), and dependency constraints pick
// the highest matching release when the fetcher supports it.
func ResolveDependencies(pkgNames []string, fetcher MetadataFetcher) ([]*Package, error) {
	resolved := make([]*Package, 0, len(pkgNames))
	visited := make(map[string]string)
	visiting := make(map[string]bool)

	var visit func(name, constraint, pinned string) error
	visit = func(name, constraint, pinned string) error {
		if visiting[name] {
			return fmt.Errorf("circular dependency detected: %s", name)
		}
		if name == "" {
			return fmt.Errorf("package name is empty")
		}
		if resolvedVersion, ok := visited[name]; ok {
			// A later constraint or pin must not silently reuse an incompatible pick.
			if pinned != "" && resolvedVersion != pinned {
				return fmt.Errorf("%s is requested as %s but was already resolved as %s", name, pinned, resolvedVersion)
			}
			if constraint != "" && !version.Satisfies(resolvedVersion, constraint) {
				return fmt.Errorf("%s version %s does not satisfy %s", name, resolvedVersion, constraint)
			}
			return nil
		}

		visiting[name] = true
		p, err := fetchMetadata(fetcher, name, constraint, pinned)
		if err != nil {
			return err
		}
		if p == nil {
			return fmt.Errorf("metadata for %s is nil", name)
		}

		dependencies := append([]string(nil), p.Dependencies...)
		seenDependencies := make(map[string]bool, len(dependencies))
		dependencyPins := make(map[string]string, len(dependencies))
		for _, dependency := range dependencies {
			depName, depVersion := SplitSpec(dependency)
			seenDependencies[depName] = true
			if depVersion == "" {
				continue
			}
			if existing, ok := dependencyPins[depName]; ok && existing != depVersion {
				return fmt.Errorf("%s requests %s at both %s and %s", name, depName, existing, depVersion)
			}
			dependencyPins[depName] = depVersion
		}
		for dependency := range p.DependencyConstraints {
			if !seenDependencies[dependency] {
				dependencies = append(dependencies, dependency)
			}
		}
		for _, dependency := range dependencies {
			depName, depVersion := SplitSpec(dependency)
			if pin, ok := dependencyPins[depName]; ok && depVersion == "" {
				depVersion = pin
			}
			if err := visit(depName, p.DependencyConstraints[depName], depVersion); err != nil {
				return err
			}
		}

		delete(visiting, name)
		visited[name] = p.Version
		resolved = append(resolved, p)
		return nil
	}

	for _, spec := range pkgNames {
		name, pinned := SplitSpec(spec)
		if err := visit(name, "", pinned); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

// fetchMetadata applies the pin and constraint rules for a single package.
func fetchMetadata(fetcher MetadataFetcher, name, constraint, pinned string) (*Package, error) {
	switch {
	case pinned != "":
		versioned, ok := fetcher.(VersionedMetadataFetcher)
		if !ok {
			return nil, fmt.Errorf("%s: pinned versions are not supported by this registry", name)
		}
		p, err := versioned.GetMetadataAt(name, pinned)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, fmt.Errorf("metadata for %s is nil", name)
		}
		if constraint != "" && !version.Satisfies(p.Version, constraint) {
			return nil, fmt.Errorf("%s version %s does not satisfy %s", name, p.Version, constraint)
		}
		return p, nil
	case constraint != "":
		if matcher, ok := fetcher.(ConstraintMetadataFetcher); ok {
			if p, err := matcher.GetMetadataMatching(name, constraint); err == nil {
				if p == nil {
					return nil, fmt.Errorf("metadata for %s is nil", name)
				}
				// The matcher may fall back to the latest release when the
				// release list is unavailable, so the constraint is checked here.
				if !version.Satisfies(p.Version, constraint) {
					return nil, fmt.Errorf("%s version %s does not satisfy %s", name, p.Version, constraint)
				}
				return p, nil
			}
			// The constraint could not be resolved from the release list; fall
			// back to the latest release so the error message stays actionable.
		}
		p, err := fetcher.GetMetadata(name)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, fmt.Errorf("metadata for %s is nil", name)
		}
		if !version.Satisfies(p.Version, constraint) {
			return nil, fmt.Errorf("%s version %s does not satisfy %s", name, p.Version, constraint)
		}
		return p, nil
	default:
		return fetcher.GetMetadata(name)
	}
}
