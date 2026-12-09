package findcmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(stdout, `Usage:
  organize-photos find <subcommand>

Subcommands:
  mounts    List paths to mounted GVFS and CIFS/Samba shares
  removable List paths to mounted removable media`)
		return 0
	}

	switch args[0] {
	case "mounts":
		return runMountsCommand(args[1:], stdout, stderr)
	case "removable":
		return runRemovableCommand(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "Unknown find subcommand %q\n\n", args[0])
		fmt.Fprintln(stderr, "Usage: organize-photos find <mounts|removable>")
		return 2
	}
}

func runMountsCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("find mounts", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "Usage: organize-photos find mounts")
		return 2
	}

	runtimeDir := os.Getenv("XDG_RUNTIME_DIR")
	if runtimeDir == "" {
		runtimeDir = filepath.Join("/run/user", strconv.Itoa(os.Getuid()))
	}
	mounts, err := findMounts(runtimeDir, "/proc/self/mountinfo")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	if len(mounts) == 0 {
		fmt.Fprintln(stdout, "No mounted network shares found")
		return 0
	}
	for _, mount := range mounts {
		fmt.Fprintln(stdout, mount)
	}
	return 0
}

func runRemovableCommand(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("find removable", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(stderr, "Usage: organize-photos find removable")
		return 2
	}

	mounts, err := findRemovableMounts("/proc/self/mountinfo", "/sys")
	if err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	if len(mounts) == 0 {
		fmt.Fprintln(stdout, "No removable media mounts found")
		return 0
	}
	for _, mount := range mounts {
		fmt.Fprintln(stdout, mount)
	}
	return 0
}

func findGVFSMounts(runtimeDir string) ([]string, error) {
	root := filepath.Join(runtimeDir, "gvfs")
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read GVFS mount directory %q: %w", root, err)
	}

	var mounts []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		mounts = append(mounts, filepath.Join(root, entry.Name()))
	}
	sort.Strings(mounts)
	return mounts, nil
}

func findMounts(runtimeDir, mountInfoPath string) ([]string, error) {
	gvfsMounts, err := findGVFSMounts(runtimeDir)
	if err != nil {
		return nil, err
	}
	cifsMounts, err := findCIFSMounts(mountInfoPath)
	if err != nil {
		return nil, err
	}

	uniqueMounts := make(map[string]struct{}, len(gvfsMounts)+len(cifsMounts))
	for _, mount := range append(gvfsMounts, cifsMounts...) {
		uniqueMounts[mount] = struct{}{}
	}
	mounts := make([]string, 0, len(uniqueMounts))
	for mount := range uniqueMounts {
		mounts = append(mounts, mount)
	}
	sort.Strings(mounts)
	return mounts, nil
}

func findCIFSMounts(mountInfoPath string) ([]string, error) {
	data, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return nil, fmt.Errorf("read mount information %q: %w", mountInfoPath, err)
	}

	mounts := make(map[string]struct{})
	for lineNumber, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		separator := -1
		for i, field := range fields {
			if field == "-" {
				separator = i
				break
			}
		}
		if len(fields) < 6 || separator < 6 || separator+2 >= len(fields) {
			return nil, fmt.Errorf("parse mount information %q: invalid line %d", mountInfoPath, lineNumber+1)
		}
		filesystem := fields[separator+1]
		if strings.EqualFold(filesystem, "cifs") || strings.EqualFold(filesystem, "smb3") {
			mounts[unescapeMountInfo(fields[4])] = struct{}{}
		}
	}

	result := make([]string, 0, len(mounts))
	for mount := range mounts {
		result = append(result, mount)
	}
	sort.Strings(result)
	return result, nil
}

func findRemovableMounts(mountInfoPath, sysRoot string) ([]string, error) {
	data, err := os.ReadFile(mountInfoPath)
	if err != nil {
		return nil, fmt.Errorf("read mount information %q: %w", mountInfoPath, err)
	}

	mounts := make(map[string]struct{})
	for lineNumber, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 6 {
			return nil, fmt.Errorf("parse mount information %q: invalid line %d", mountInfoPath, lineNumber+1)
		}
		device := fields[2]
		parts := strings.Split(device, ":")
		if len(parts) != 2 {
			return nil, fmt.Errorf("parse mount information %q: invalid device number %q on line %d", mountInfoPath, device, lineNumber+1)
		}
		if _, err := strconv.Atoi(parts[0]); err != nil {
			return nil, fmt.Errorf("parse mount information %q: invalid device number %q on line %d", mountInfoPath, device, lineNumber+1)
		}
		if _, err := strconv.Atoi(parts[1]); err != nil {
			return nil, fmt.Errorf("parse mount information %q: invalid device number %q on line %d", mountInfoPath, device, lineNumber+1)
		}

		removable, err := isRemovableBlockDevice(sysRoot, device)
		if err != nil {
			return nil, err
		}
		if removable {
			mounts[unescapeMountInfo(fields[4])] = struct{}{}
		}
	}

	result := make([]string, 0, len(mounts))
	for mount := range mounts {
		result = append(result, mount)
	}
	sort.Strings(result)
	return result, nil
}

func isRemovableBlockDevice(sysRoot, device string) (bool, error) {
	root, err := filepath.EvalSymlinks(sysRoot)
	if err != nil {
		return false, fmt.Errorf("resolve sysfs root %q: %w", sysRoot, err)
	}
	devicePath, err := filepath.EvalSymlinks(filepath.Join(root, "dev", "block", device))
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("resolve sysfs block device %q: %w", device, err)
	}
	relative, err := filepath.Rel(root, devicePath)
	if err != nil {
		return false, fmt.Errorf("check sysfs block device %q: %w", device, err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return false, fmt.Errorf("sysfs block device %q resolves outside %q", device, root)
	}

	for path := devicePath; ; {
		data, err := os.ReadFile(filepath.Join(path, "removable"))
		if err == nil {
			value := strings.TrimSpace(string(data))
			if value == "1" {
				return true, nil
			}
			if value != "0" {
				return false, fmt.Errorf("read removable flag for sysfs block device %q: invalid value %q", device, value)
			}
		} else if !os.IsNotExist(err) {
			return false, fmt.Errorf("read removable flag for sysfs block device %q: %w", device, err)
		}
		if path == root {
			return false, nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false, nil
		}
		path = parent
	}
}

func unescapeMountInfo(path string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(path)
}
