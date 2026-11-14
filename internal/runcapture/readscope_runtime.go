package runcapture

import (
	"debug/macho"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
)

// The OS entries are reviewed source paths, not broad OS-directory grants.
// Apple dyld fd8d0c4d52320ebf64db34f3cb280310d905c5ae:
// include/mach-o/dyld_cache_format.h:629,648-650 and
// dyld/DyldProcessConfig.cpp:645,1667-1701.
var captureReviewedOSImages = []string{
	"/usr/lib/dyld",
	"/usr/lib/system/libsystem_kernel.dylib",
	"/usr/lib/system/libsystem_platform.dylib",
	"/usr/lib/system/libsystem_pthread.dylib",
}

var captureReviewedCacheDirectories = []string{
	"/System/Library/dyld",
	"/System/Volumes/Preboot/Cryptexes/OS/System/Library/dyld",
	"/private/preboot/Cryptexes/OS/System/Library/dyld",
	"/System/Cryptexes/OS/System/Library/dyld",
}

// Apple libiconv f96c1fcdbb308374e39290676b5fea40a3859d17:
// citrus_esdb.c:201-212 uses alias/directory lookup; citrus_lookup.c:144-148
// opens the exact .db names. Owned Unicode R1 Git PID 131 denied these two
// file-data reads. No i18n directory or transitive conversion grant follows.
var captureReviewedOSConversionData = []string{
	"/usr/share/i18n/esdb/esdb.alias.db",
	"/usr/share/i18n/esdb/esdb.dir.db",
	"/usr/share/i18n/esdb/UTF/UTF-8-MAC.esdb", // R2 PID11535: encoding selected by dir.db.
	"/usr/share/i18n/esdb/UTF/UTF-8.esdb",     // R3 PID15906: destination encoding from dir.db.
}

type captureReadRuntime struct {
	files, metadata, directoryData []string
}

// captureReadRuntimeFiles derives exact image files from checked native Mach-O
// load commands and the fixed reviewed OS image/cache/data manifest. No PATH,
// repository file, failed-command output or ambient DYLD variable adds a path.
// This declares static image dependencies and reviewed OS files only; it does
// not establish completeness for dlopen or optional data reads. Unsupported
// static dependencies refuse capture; diagnosed Git resource denials are checked
// separately at the confined-command seam.
func captureReadRuntimeFiles(executable string, forbidden ...string) (captureReadRuntime, error) {
	refuse := func(reason string) (captureReadRuntime, error) {
		return captureReadRuntime{}, fmt.Errorf("%w: capture read runtime unavailable (%s); capture refused and worktree kept", ErrInvalidCapture, reason)
	}
	if runtime.GOOS != "darwin" {
		return refuse("the reviewed native runtime is macOS only")
	}
	var cpu macho.Cpu
	cachePrefix := ""
	switch runtime.GOARCH {
	case "arm64":
		cpu, cachePrefix = macho.CpuArm64, "dyld_shared_cache_arm64"
	case "amd64":
		cpu, cachePrefix = macho.CpuAmd64, "dyld_shared_cache_x86_64"
	default:
		return refuse("the native architecture is unsupported")
	}
	files := map[string]bool{"/dev/null": true, "/dev/dtracehelper": true}
	// Dyld probes these reviewed cryptex selectors. R2 owned Git logs
	// require metadata only; neither selector grants descendant content.
	metadata := map[string]bool{"/System/Cryptexes/OS": true, "/System/Cryptexes/Rosetta": true}
	// Apple citrus_mapper.c:96-120 first stats mapper.dir to create its area;
	// R4 owned Git PID23076 denied metadata here. This adds no file contents.
	metadata["/usr/share/i18n/csmapper/mapper.dir"] = true
	directoryData := make(map[string]bool)
	for _, path := range captureReviewedOSImages {
		files[path] = true // Some system image names exist only in the cache.
	}
	for _, logical := range captureReviewedOSConversionData {
		canonical, err := filepath.EvalSymlinks(logical)
		if err != nil || !captureOSDataExactAlias(logical, canonical) {
			return refuse("a reviewed OS conversion database cannot be resolved safely")
		}
		fd, err := syscall.Open(canonical, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return refuse("a reviewed OS conversion database cannot be opened")
		}
		file := os.NewFile(uintptr(fd), canonical)
		info, statErr := file.Stat()
		closeErr := file.Close()
		owner, ok := captureRuntimeOwner(info)
		if statErr != nil || closeErr != nil || !ok || owner != 0 || !info.Mode().IsRegular() || info.Mode()&0022 != 0 {
			return refuse("a reviewed OS conversion database has an untrusted identity")
		}
		// Both are exact file literals: preserve the reviewed logical name and
		// its checked OS-root spelling, never a containing directory grant.
		files[logical], files[canonical] = true, true
	}
	for _, directory := range captureReviewedCacheDirectories {
		entries, err := os.ReadDir(directory)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return refuse("a reviewed OS cache directory cannot be inspected")
		}
		if len(entries) > 512 {
			return refuse("the reviewed OS cache inventory exceeds its bound")
		}
		selectedCache := false
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasPrefix(entry.Name(), cachePrefix) {
				continue
			}
			path, err := filepath.EvalSymlinks(filepath.Join(directory, entry.Name()))
			if err != nil {
				return refuse("a selected OS cache file cannot be resolved")
			}
			info, err := os.Stat(path)
			owner, ok := captureRuntimeOwner(info)
			if err != nil || !ok || owner != 0 || !info.Mode().IsRegular() || info.Mode()&0022 != 0 || !captureSystemImagePath(path) {
				return refuse("a selected OS cache file has an untrusted identity")
			}
			files[path] = true
			selectedCache = true
		}
		if selectedCache {
			canonical, err := filepath.EvalSymlinks(directory)
			if err != nil {
				return refuse("a selected OS cache directory cannot be resolved")
			}
			// CacheFinder opens the directory FD. Exact literal data only,
			// not a dyld/System/Cryptex subtree content grant.
			directoryData[canonical] = true
		}
	}
	seen := make(map[string]bool)
	var visit func(string, []string) error
	executableDir := filepath.Dir(executable)
	visit = func(path string, inheritedRpaths []string) error {
		if seen[path] {
			return nil
		}
		if len(seen) >= 128 {
			return fmt.Errorf("native image closure exceeds its bound")
		}
		seen[path] = true
		for _, root := range forbidden {
			if root != "" && (path == root || strings.HasPrefix(path, root+string(os.PathSeparator))) {
				return fmt.Errorf("native runtime image is inside a capture data root")
			}
		}
		fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return fmt.Errorf("native runtime image %q cannot be opened", filepath.Base(path))
		}
		file := os.NewFile(uintptr(fd), path)
		defer file.Close()
		info, err := file.Stat()
		owner, ok := captureRuntimeOwner(info)
		if err != nil || !ok || (owner != 0 && owner != os.Getuid()) || !info.Mode().IsRegular() || info.Mode()&0022 != 0 {
			return fmt.Errorf("native runtime image %q has unsafe ownership or mode", filepath.Base(path))
		}
		image, err := macho.NewFile(file)
		if err != nil {
			fat, fatErr := macho.NewFatFile(file)
			if fatErr != nil {
				return fmt.Errorf("native runtime image %q is not Mach-O", filepath.Base(path))
			}
			for _, arch := range fat.Arches {
				if arch.Cpu == cpu {
					image = arch.File
					break
				}
			}
		}
		if image == nil || image.Cpu != cpu || (image.Type != macho.TypeExec && image.Type != macho.TypeDylib) {
			return fmt.Errorf("native runtime image %q has an unsupported architecture/type", filepath.Base(path))
		}
		files[path] = true
		expand := func(value string) string {
			switch {
			case strings.HasPrefix(value, "@loader_path/"):
				return filepath.Join(filepath.Dir(path), strings.TrimPrefix(value, "@loader_path/"))
			case strings.HasPrefix(value, "@executable_path/"):
				return filepath.Join(executableDir, strings.TrimPrefix(value, "@executable_path/"))
			default:
				return value
			}
		}
		var rpaths []string
		for _, load := range image.Loads {
			if rpath, ok := load.(*macho.Rpath); ok {
				expanded := expand(rpath.Path)
				if !filepath.IsAbs(expanded) {
					return fmt.Errorf("native runtime has an unsupported relative rpath")
				}
				rpaths = append(rpaths, filepath.Clean(expanded))
			}
		}
		rpaths = append(rpaths, inheritedRpaths...)
		// debug/macho's ImportedLibraries omits weak/reexport/upward commands.
		// Decode every dylib-load form, excluding LC_ID_DYLIB (the image's ID).
		var libraries []string
		for _, load := range image.Loads {
			raw := load.Raw()
			if len(raw) < 8 {
				return fmt.Errorf("native runtime contains a truncated load command")
			}
			switch image.ByteOrder.Uint32(raw[:4]) &^ uint32(0x80000000) {
			case 0x0c, 0x18, 0x1f, 0x20, 0x23:
				if len(raw) < 24 {
					return fmt.Errorf("native runtime contains a truncated dylib command")
				}
				offset := image.ByteOrder.Uint32(raw[8:12])
				if offset < 24 || uint64(offset) >= uint64(len(raw)) {
					return fmt.Errorf("native runtime contains an invalid dylib name")
				}
				name := string(raw[offset:])
				end := strings.IndexByte(name, 0)
				if end <= 0 {
					return fmt.Errorf("native runtime contains an unterminated dylib name")
				}
				libraries = append(libraries, name[:end])
			}
		}
		for _, library := range libraries {
			var candidates []string
			if strings.HasPrefix(library, "@rpath/") {
				for _, rpath := range rpaths {
					candidates = append(candidates, filepath.Join(rpath, strings.TrimPrefix(library, "@rpath/")))
				}
			} else {
				candidates = append(candidates, expand(library))
			}
			resolved := ""
			for _, candidate := range candidates {
				if !filepath.IsAbs(candidate) {
					continue
				}
				candidate = filepath.Clean(candidate)
				// Retain the checked load-command spelling for dyld's
				// fileExists/realpath traversal. Content permission remains
				// attached only to the separately resolved native image.
				for ancestor := candidate; ; ancestor = filepath.Dir(ancestor) {
					metadata[ancestor] = true
					if ancestor == "/" {
						break
					}
				}
				canonical, err := filepath.EvalSymlinks(candidate)
				if err == nil {
					resolved = canonical
					break
				}
				if os.IsNotExist(err) && captureSystemImagePath(candidate) {
					// A trusted image names this exact system cache member. No
					// directory grant or arbitrary missing dependency is added.
					files[candidate] = true
					resolved = candidate
					break
				}
			}
			if resolved == "" {
				return fmt.Errorf("native runtime dependency %q is unsupported or unavailable", filepath.Base(library))
			}
			if _, err := os.Stat(resolved); os.IsNotExist(err) && captureSystemImagePath(resolved) {
				continue
			}
			if err := visit(resolved, rpaths); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(executable, nil); err != nil {
		return refuse(err.Error())
	}
	sorted := func(values map[string]bool) []string {
		var out []string
		for path := range values {
			out = append(out, path)
		}
		sort.Strings(out)
		return out
	}
	return captureReadRuntime{files: sorted(files), metadata: sorted(metadata), directoryData: sorted(directoryData)}, nil
}

func captureRuntimeOwner(info os.FileInfo) (int, bool) {
	if info == nil {
		return 0, false
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return int(owner.Uid), true
}

// A reviewed OS data name may have its exact counterpart under an OS root
// alias. Resolving to another filename, arbitrary OS file or data root refuses.
func captureOSDataExactAlias(logical, canonical string) bool {
	for _, root := range []string{"", "/System/Volumes/Preboot/Cryptexes/OS", "/private/preboot/Cryptexes/OS", "/System/Cryptexes/OS"} {
		if canonical == root+logical {
			return true
		}
	}
	return false
}

func captureSystemImagePath(path string) bool {
	for _, prefix := range []string{"/usr/lib/", "/System/Library/", "/System/Volumes/Preboot/Cryptexes/OS/", "/private/preboot/Cryptexes/OS/", "/System/Cryptexes/OS/"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}
