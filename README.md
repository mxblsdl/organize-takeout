# organize-photos

A dependency-free Go CLI for organizing Google Photos Takeout media by date.
It reads Takeout JSON sidecars first, then EXIF dates, then dates in filenames.
The `zip` command streams media directly from archive files without extracting
them, and `existing` organizes files that have already been extracted.
The tool currently supports Linux.

## Install

If Go is installed, install directly from GitHub:

```sh
go install github.com/mxblsdl/organize-takeout@latest
```

Ensure Go's binary directory is in your `PATH`:

```sh
# Linux
export PATH="$(go env GOPATH)/bin:$PATH"
```

Build the executable from a checkout:

```sh
go build -o organize-photos .
```

Place the resulting binary in a directory on your `PATH` to run it from
anywhere. The program uses only the Go standard library.

For example, on Linux:

```sh
go build -o "$HOME/.local/bin/organize-photos" .
```

## Usage

Organize a single Takeout `.zip` file, or all `.zip` files in a Takeout folder:

```sh
organize-photos zip ~/Downloads/takeout-20261123T034852Z-1-001.zip ~/Photos-Backup
organize-photos zip ~/Downloads/takeout ~/Photos-Backup
organize-photos zip --dry-run ~/Downloads/takeout-20261123T034852Z-1-001.zip ~/Photos-Backup
organize-photos zip --dry-run ~/Downloads/takeout ~/Photos-Backup
```

Organize media in an already-extracted folder (moves files by default):

```sh
organize-photos existing ~/loose-photos /mnt/usbdrive/Photos-Backup
organize-photos existing --copy ~/loose-photos /mnt/usbdrive/Photos-Backup
```

Import media from an SD card or folder (copies files, leaving the source untouched):

```sh
organize-photos import /media/$USER/SDCARD/DCIM ~/Photos-Backup
organize-photos import --dry-run /media/$USER/SDCARD/DCIM ~/Photos-Backup
```

Find mounted GVFS and Samba/CIFS network-share paths:

```sh
organize-photos find mounts
```

The command lists GVFS paths under `$XDG_RUNTIME_DIR/gvfs` (or
`/run/user/<user-id>/gvfs` when `XDG_RUNTIME_DIR` is unset) and CIFS/Samba
mountpoints found in `/proc/self/mountinfo`. A CIFS share mounted at
`/mnt/photos`, for example, is listed as `/mnt/photos`. Use a printed path as
the source or destination for `import` or `existing`.

Find mounted removable media paths:

```sh
organize-photos find removable
```

The command lists mount paths backed by Linux block devices marked removable
in sysfs. Use a printed path as the source for `import`.

The `existing` and `import` commands support:

- `--structure year|year-month|year-month-day` (default: `year-month`)
- `--utc` to bucket JSON dates using UTC instead of local time
- `--dry-run` to report actions without changing files

Before writing or moving files, `zip`, `existing`, and `import` ask for
confirmation if any required date folders are missing. The prompt shows the
folders that would be created; answer `y` or `yes` to continue. Any other
response, including end-of-input, cancels the operation. `--dry-run` does not
prompt because it does not create folders.

The `existing` command also supports `--remove-duplicates`, which removes a
source file when identical content is already present in the destination
(ignored with `--copy`). `import` always copies and leaves source files intact.
Existing-file duplicates are checked across the destination tree; ZIP duplicates
are checked in their target folder. Differing files with the same name are
preserved with a numeric suffix.

Files in ZIP archives with no usable date are placed in `Unknown_Date`. For
`existing` and `import`, the file's modified time is the final date fallback.
JSON and HTML files are not copied or moved. Dates are applied to the modified
time of files written from ZIP archives.

## Development

Run the tests with:

```sh
go test ./...
```
