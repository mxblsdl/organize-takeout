package findcmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindGVFSMounts(t *testing.T) {
	runtimeDir := t.TempDir()
	gvfsDir := filepath.Join(runtimeDir, "gvfs")
	for _, name := range []string{"smb-share:server=nas,share=photos", "smb-share:server=nas,share=backup"} {
		if err := os.MkdirAll(filepath.Join(gvfsDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(gvfsDir, "not-a-mount"), []byte("ignored"), 0o644); err != nil {
		t.Fatal(err)
	}

	mounts, err := findGVFSMounts(runtimeDir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join(gvfsDir, "smb-share:server=nas,share=backup"),
		filepath.Join(gvfsDir, "smb-share:server=nas,share=photos"),
	}
	if strings.Join(mounts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("findGVFSMounts() = %v, want %v", mounts, want)
	}
}

func TestFindMountsIncludesCIFSMountpoint(t *testing.T) {
	root := t.TempDir()
	runtimeDir := filepath.Join(root, "runtime")
	gvfsPath := filepath.Join(runtimeDir, "gvfs", "smb-share:server=nas,share=photos")
	if err := os.MkdirAll(gvfsPath, 0o755); err != nil {
		t.Fatal(err)
	}
	mountInfo := filepath.Join(root, "mountinfo")
	content := "24 1 0:42 / /mnt/photo\\040archive rw - cifs //nas/photos rw\n" +
		"25 1 8:1 / /mnt/local rw - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(mountInfo, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	mounts, err := findMounts(runtimeDir, mountInfo)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/mnt/photo archive", gvfsPath}
	if strings.Join(mounts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("findMounts() = %v, want %v", mounts, want)
	}
}

func TestFindRemovableMounts(t *testing.T) {
	root := t.TempDir()
	sysRoot := filepath.Join(root, "sys")
	device := filepath.Join(sysRoot, "devices", "pci0000:00", "block", "sdb")
	partition := filepath.Join(device, "sdb1")
	if err := os.MkdirAll(partition, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(device, "removable"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blockLinks := filepath.Join(sysRoot, "dev", "block")
	if err := os.MkdirAll(blockLinks, 0o755); err != nil {
		t.Fatal(err)
	}
	target, err := filepath.Rel(blockLinks, partition)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(blockLinks, "8:17")); err != nil {
		t.Fatal(err)
	}

	mountInfo := filepath.Join(root, "mountinfo")
	content := "24 1 8:17 / /media/user/SD\\040Card rw,nosuid - vfat /dev/sdb1 rw\n" +
		"25 1 8:1 / /mnt/internal rw - ext4 /dev/sda1 rw\n" +
		"26 1 0:42 / /run/user/1000/doc rw - fuse.portal portal rw\n"
	if err := os.WriteFile(mountInfo, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	mounts, err := findRemovableMounts(mountInfo, sysRoot)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/media/user/SD Card"}
	if strings.Join(mounts, "\n") != strings.Join(want, "\n") {
		t.Fatalf("findRemovableMounts() = %v, want %v", mounts, want)
	}
}
