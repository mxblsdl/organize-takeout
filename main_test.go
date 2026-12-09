package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestHelpDescribesAllSourceTypes(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(help) exit code = %d; stderr: %s", code, stderr.String())
	}
	help := stdout.String()
	for _, text := range []string{"Organize photos and videos", "Takeout", "SD card", "already-extracted folder"} {
		if !strings.Contains(help, text) {
			t.Fatalf("help missing %q: %s", text, help)
		}
	}
}

func TestDateIndexDuplicateAndEditedCandidates(t *testing.T) {
	index := newDateIndex()
	addMetadata(index, "photos/IMG_1000.jpg(2).json", []byte(`{"title":"IMG_1000.jpg","photoTakenTime":{"timestamp":"1600000000"}}`))
	addMetadata(index, "photos/IMG_1000.jpg.json", []byte(`{"title":"IMG_1000.jpg","photoTakenTime":{"timestamp":"1600000001"}}`))

	for name, want := range map[string]int64{
		"IMG_1000(2).jpg":     1600000000,
		"IMG_1000-edited.jpg": 1600000001,
	} {
		if ts, ok := index.lookup("photos", name); !ok || ts != want {
			t.Fatalf("lookup(%q) = %d, %t; want %d and true", name, ts, ok, want)
		}
	}
}

func TestDateFromFilename(t *testing.T) {
	date, ok := dateFromFilename("photo_2020-02-29_edited.jpg")
	if !ok || date.Format("2006-01-02") != "2020-02-29" {
		t.Fatalf("dateFromFilename returned %v, %t", date, ok)
	}
	if _, ok := dateFromFilename("photo_2021-02-29.jpg"); ok {
		t.Fatal("invalid calendar date should not match")
	}
}

func TestOrganizeZipsAcceptsZipFile(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "takeout.zip")
	dest := filepath.Join(root, "organized")
	makeZip(t, source, map[string][]byte{
		"Takeout/Google Photos/photo_20200615.jpg": []byte("photo"),
	})

	var stdout, stderr bytes.Buffer
	if err := organizeZips(source, dest, options{structure: "year-month", utc: true}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "Starting transfer from ZIP archives...") {
		t.Fatalf("missing transfer-start message: %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(dest, "2020", "06", "photo_20200615.jpg")); err != nil {
		t.Fatalf("zip output not found: %v", err)
	}
}

func TestExifDateFromTIFF(t *testing.T) {
	const rootOffset = 8
	const exifOffset = 26
	const dateOffset = 44
	dateValue := []byte("2021:08:09 10:11:12\x00")
	data := make([]byte, dateOffset+len(dateValue))
	copy(data[:2], "II")
	binary.LittleEndian.PutUint16(data[2:4], 42)
	binary.LittleEndian.PutUint32(data[4:8], rootOffset)
	binary.LittleEndian.PutUint16(data[rootOffset:rootOffset+2], 1)
	rootEntry := data[rootOffset+2 : rootOffset+14]
	binary.LittleEndian.PutUint16(rootEntry[:2], 0x8769)
	binary.LittleEndian.PutUint16(rootEntry[2:4], 4)
	binary.LittleEndian.PutUint32(rootEntry[4:8], 1)
	binary.LittleEndian.PutUint32(rootEntry[8:12], exifOffset)
	binary.LittleEndian.PutUint16(data[exifOffset:exifOffset+2], 1)
	exifEntry := data[exifOffset+2 : exifOffset+14]
	binary.LittleEndian.PutUint16(exifEntry[:2], 0x9003)
	binary.LittleEndian.PutUint16(exifEntry[2:4], 2)
	binary.LittleEndian.PutUint32(exifEntry[4:8], uint32(len(dateValue)))
	binary.LittleEndian.PutUint32(exifEntry[8:12], dateOffset)
	copy(data[dateOffset:], dateValue)

	date, ok := exifDate(data)
	if !ok || date.Format("2006-01-02 15:04:05") != "2021-08-09 10:11:12" {
		t.Fatalf("exifDate returned %v, %t", date, ok)
	}
}

func TestOrganizeZipsIndexesSidecarsAcrossArchivesAndDeduplicates(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "takeout")
	dest := filepath.Join(root, "organized")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}

	makeZip(t, filepath.Join(source, "01-media.zip"), map[string][]byte{
		"Takeout/Google Photos/Album/photo.jpg":       []byte("first image"),
		"Takeout/Google Photos/Album/no-date.bin":     []byte("unknown"),
		"Takeout/Google Photos/Other Album/photo.jpg": []byte("different image"),
	})
	makeZip(t, filepath.Join(source, "02-sidecars.zip"), map[string][]byte{
		"Takeout/Google Photos/Album/photo.jpg.json":       []byte(`{"title":"photo.jpg","photoTakenTime":{"timestamp":"1598918400"}}`),
		"Takeout/Google Photos/Other Album/photo.jpg.json": []byte(`{"title":"photo.jpg","photoTakenTime":{"timestamp":"1598918400"}}`),
	})
	makeZip(t, filepath.Join(source, "03-duplicates.zip"), map[string][]byte{
		"Takeout/Google Photos/Album/photo.jpg": []byte("first image"),
	})

	var stdout, stderr bytes.Buffer
	if err := organizeZips(source, dest, options{structure: "year-month", utc: true}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dest, "2020", "09", "photo.jpg")); err != nil {
		t.Fatalf("dated file not found: %v", err)
	}
	collision, err := os.ReadFile(filepath.Join(dest, "2020", "09", "photo_1.jpg"))
	if err != nil || string(collision) != "different image" {
		t.Fatalf("different same-named photo should be retained with suffix: %q, %v", collision, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "Unknown_Date", "no-date.bin")); err != nil {
		t.Fatalf("undated file not found: %v", err)
	}
	if !strings.Contains(stdout.String(), "duplicate:") || !strings.Contains(stdout.String(), "date from JSON:") {
		t.Fatalf("missing summary counts: %s", stdout.String())
	}
}

func TestOrganizeExistingMovesAndCopies(t *testing.T) {
	t.Run("move", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		dest := filepath.Join(root, "dest")
		if err := os.Mkdir(source, 0o755); err != nil {
			t.Fatal(err)
		}
		sourceFile := filepath.Join(source, "IMG_20200615.jpg")
		if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(sourceFile+".json", []byte(`{"title":"IMG_20200615.jpg","photoTakenTime":{"timestamp":"1598918400"}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if err := organizeExisting(source, dest, options{structure: "year-month", utc: true}, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stdout.String(), "Starting to move files...") {
			t.Fatalf("missing move-start message: %s", stdout.String())
		}
		if _, err := os.Stat(sourceFile); !os.IsNotExist(err) {
			t.Fatal("source file should be moved")
		}
		if _, err := os.Stat(filepath.Join(dest, "2020", "09", "IMG_20200615.jpg")); err != nil {
			t.Fatalf("moved file not found: %v", err)
		}
	})

	t.Run("copy", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		dest := filepath.Join(root, "dest")
		if err := os.Mkdir(source, 0o755); err != nil {
			t.Fatal(err)
		}
		sourceFile := filepath.Join(source, "IMG_20200615.jpg")
		if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if err := organizeExisting(source, dest, options{structure: "year-month", copyFiles: true}, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stdout.String(), "Starting to copy files...") {
			t.Fatalf("missing copy-start message: %s", stdout.String())
		}
		if _, err := os.Stat(sourceFile); err != nil {
			t.Fatal("copy must preserve source file")
		}
		if _, err := os.Stat(filepath.Join(dest, "2020", "06", "IMG_20200615.jpg")); err != nil {
			t.Fatalf("copied file not found: %v", err)
		}
	})

	t.Run("dry run", func(t *testing.T) {
		root := t.TempDir()
		source := filepath.Join(root, "source")
		dest := filepath.Join(root, "dest")
		if err := os.Mkdir(source, 0o755); err != nil {
			t.Fatal(err)
		}
		sourceFile := filepath.Join(source, "IMG_20200615.jpg")
		if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
			t.Fatal(err)
		}
		var stdout, stderr bytes.Buffer
		if err := organizeExisting(source, dest, options{structure: "year-month", dryRun: true}, &stdout, &stderr); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(sourceFile); err != nil {
			t.Fatal("dry run must preserve source file")
		}
		if _, err := os.Stat(dest); !os.IsNotExist(err) {
			t.Fatal("dry run must not create destination")
		}
	})
}

func TestOrganizeExistingResolvesMultipleSidecarsConcurrently(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}

	const fileCount = 16
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("photo-%02d.jpg", i)
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		metadata := fmt.Sprintf(`{"title":%q,"photoTakenTime":{"timestamp":"1598918400"}}`, name)
		if err := os.WriteFile(filepath.Join(source, name+".json"), []byte(metadata), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var stdout, stderr bytes.Buffer
	if err := organizeExisting(source, dest, options{
		structure: "year-month", utc: true, copyFiles: true,
	}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < fileCount; i++ {
		name := fmt.Sprintf("photo-%02d.jpg", i)
		if _, err := os.Stat(filepath.Join(dest, "2020", "09", name)); err != nil {
			t.Fatalf("resolved file %q not found: %v", name, err)
		}
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected errors: %s", stderr.String())
	}
}

func TestOrganizeExistingRemovesDestinationDuplicates(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dest := filepath.Join(root, "dest")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dest, "somewhere", "IMG_20200615.jpg")
	if err := os.MkdirAll(filepath.Dir(existing), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("same content"), 0o644); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(source, "IMG_20200615.jpg")
	if err := os.WriteFile(sourceFile, []byte("same content"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := organizeExisting(source, dest, options{
		structure: "year-month", removeDuplicates: true,
	}, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sourceFile); !os.IsNotExist(err) {
		t.Fatal("duplicate source file should be removed")
	}
	if !strings.Contains(stdout.String(), "duplicate:") {
		t.Fatalf("duplicate count missing from output: %s", stdout.String())
	}
}

func makeZip(t *testing.T, filename string, entries map[string][]byte) {
	t.Helper()
	file, err := os.Create(filename)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := entries[name]
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(help) exit code = %d", code)
	}
	if !strings.Contains(stdout.String(), "organize-photos <command>") {
		t.Fatalf("unexpected help: %s", stdout.String())
	}
}

func TestRunImportCopiesFilesIntoYearMonthFolders(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "sd-card")
	dest := filepath.Join(root, "photos")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(source, "IMG_20200615.jpg")
	if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", source, dest}, strings.NewReader("y\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("run(import) exit code = %d; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), filepath.Join(dest, "2020", "06")) {
		t.Fatalf("confirmation should show planned destination folder: %s", stderr.String())
	}
	if _, err := os.Stat(sourceFile); err != nil {
		t.Fatalf("import should leave the source file untouched: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "2020", "06", "IMG_20200615.jpg")); err != nil {
		t.Fatalf("imported file not found in year/month folder: %v", err)
	}
}

func TestRunMountsPrintsGVFSPaths(t *testing.T) {
	runtimeDir := t.TempDir()
	mountPath := filepath.Join(runtimeDir, "gvfs", "smb-share:server=nas,share=photos")
	if err := os.MkdirAll(mountPath, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_RUNTIME_DIR", runtimeDir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"find", "mounts"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(find mounts) exit code = %d; stderr: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), mountPath) {
		t.Fatalf("run(find mounts) output does not include %q: %s", mountPath, stdout.String())
	}
}

func TestRunFindHelpListsSubcommands(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"find"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(find) exit code = %d; stderr: %s", code, stderr.String())
	}
	for _, subcommand := range []string{"mounts", "removable"} {
		if !strings.Contains(stdout.String(), subcommand) {
			t.Fatalf("find help missing %q: %s", subcommand, stdout.String())
		}
	}
}

func TestRunImportDeclinesWhenDestinationFoldersAreMissing(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "sd-card")
	dest := filepath.Join(root, "usb-drive")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(source, "IMG_20200615.jpg")
	if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", source, dest}, strings.NewReader("n\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("run(import) exit code = %d; stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(sourceFile); err != nil {
		t.Fatal("declining confirmation should preserve source files")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("declining confirmation should not create the destination")
	}
	if !strings.Contains(stderr.String(), "Cancelled") {
		t.Fatalf("expected cancellation message, got: %s", stderr.String())
	}
}

func TestRunExistingCancelsAtEOFWithoutMovingFiles(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dest := filepath.Join(root, "usb-drive")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(source, "IMG_20200615.jpg")
	if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"existing", source, dest}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(existing) exit code = %d; stderr: %s", code, stderr.String())
	}
	if _, err := os.Stat(sourceFile); err != nil {
		t.Fatal("end-of-input should cancel before moving source files")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("end-of-input should cancel before creating destination folders")
	}
	if !strings.Contains(stderr.String(), "Cancelled") {
		t.Fatalf("expected cancellation message, got: %s", stderr.String())
	}
}

func TestRunImportSkipsConfirmationWhenTargetFolderExists(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "sd-card")
	dest := filepath.Join(root, "photos")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dest, "2020", "06")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	sourceFile := filepath.Join(source, "IMG_20200615.jpg")
	if err := os.WriteFile(sourceFile, []byte("photo"), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run([]string{"import", source, dest}, strings.NewReader(""), &stdout, &stderr); code != 0 {
		t.Fatalf("run(import) exit code = %d; stderr: %s", code, stderr.String())
	}
	if strings.Contains(stderr.String(), "Continue?") {
		t.Fatalf("confirmation should not be requested when target folders exist: %s", stderr.String())
	}
	if _, err := os.Stat(filepath.Join(target, filepath.Base(sourceFile))); err != nil {
		t.Fatalf("imported file not found: %v", err)
	}
}

func TestMissingFoldersIncludesMissingPhotosRoot(t *testing.T) {
	root := t.TempDir()
	photos := filepath.Join(root, "Photos")
	target := filepath.Join(photos, "2020", "06")

	missing, err := missingFolders([]string{target})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		photos,
		filepath.Join(photos, "2020"),
		target,
	}
	if strings.Join(missing, "\n") != strings.Join(want, "\n") {
		t.Fatalf("missingFolders() = %v, want %v", missing, want)
	}
}

func TestRunZipPromptsBeforeCreatingDestinationFolders(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "takeout")
	dest := filepath.Join(root, "usb-drive")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	makeZip(t, filepath.Join(source, "media.zip"), map[string][]byte{
		"photo_20200615.jpg": []byte("photo"),
	})

	var stdout, stderr bytes.Buffer
	if code := run([]string{"zip", source, dest}, strings.NewReader("y\n"), &stdout, &stderr); code != 0 {
		t.Fatalf("run(zip) exit code = %d; stderr: %s", code, stderr.String())
	}
	target := filepath.Join(dest, "2020", "06", "photo_20200615.jpg")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("zip output not found: %v", err)
	}
	if !strings.Contains(stderr.String(), filepath.Dir(target)) {
		t.Fatalf("confirmation should show planned destination folder: %s", stderr.String())
	}
}
