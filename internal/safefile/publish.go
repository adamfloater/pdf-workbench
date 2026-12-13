// Package safefile enforces the one rule the whole application depends on:
// an input PDF is never written to. Every output path is checked against every
// input path, and generated files are published atomically into place instead
// of being written directly to their destination.
package safefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// overwriteInputMessage is the exact wording from
// specs/001-merge-and-organise/contracts/api-and-engines.md §3, endpoint 5, so
// the loopback server can display it without translation.
const overwriteInputMessage = "Cannot overwrite an original input PDF. Please choose a new file name."

// foldCase reports whether path comparisons ignore case. Windows volumes are
// case-insensitive by default; macOS and Linux volumes usually are not, so the
// decision follows the platform and is a variable so tests can simulate either
// behaviour on any machine.
var foldCase = runtime.GOOS == "windows"

// renameFile is os.Rename, a variable so tests can force the copy fallback
// that fires when a network share refuses the rename.
var renameFile = os.Rename

// SameFile reports whether pathA and pathB refer to the same file path,
// resolving symlinks where the target exists and comparing parent + clean
// basename case-insensitively on Windows when the target does not yet exist.
func SameFile(pathA, pathB string) (bool, error) {
	if strings.TrimSpace(pathA) == "" || strings.TrimSpace(pathB) == "" {
		return false, nil
	}

	resolvedA, err := canonicalise(pathA)
	if err != nil {
		return false, err
	}
	resolvedB, err := canonicalise(pathB)
	if err != nil {
		return false, err
	}
	if equalPath(resolvedA, resolvedB) {
		return true, nil
	}

	// Two different paths can still be one file on disk: a hard link, or the
	// same file reached through a different spelling. Never report "different"
	// when the file system says otherwise, because that would let a write land
	// on an original.
	infoA, errA := os.Stat(resolvedA)
	infoB, errB := os.Stat(resolvedB)
	if errA == nil && errB == nil {
		return os.SameFile(infoA, infoB), nil
	}

	return false, nil
}

// ValidateOutputPath returns a plain-English error if outputPath is empty,
// points to an existing directory, or matches any path in inputPaths via
// SameFile.
func ValidateOutputPath(outputPath string, inputPaths []string) error {
	if strings.TrimSpace(outputPath) == "" {
		return errors.New("Please choose a file name before saving.")
	}

	if info, err := os.Stat(outputPath); err == nil && info.IsDir() {
		return fmt.Errorf("%q is a folder, not a file. Please choose a file name.", filepath.Base(outputPath))
	}

	for _, inputPath := range inputPaths {
		if strings.TrimSpace(inputPath) == "" {
			continue
		}

		same, err := SameFile(outputPath, inputPath)
		if err != nil {
			// If the comparison cannot be made, refuse to write. Failing closed
			// costs the user a second attempt; failing open could destroy an
			// original document.
			return fmt.Errorf(
				"Could not check whether %q is one of your original files. Please choose a different file name. (%v)",
				filepath.Base(outputPath), err,
			)
		}
		if same {
			return errors.New(overwriteInputMessage)
		}
	}

	return nil
}

// NextAvailablePath returns candidate unchanged if it does not exist on disk;
// otherwise returns "<dir>/<stem> (1).pdf", "<dir>/<stem> (2).pdf", etc.
func NextAvailablePath(candidate string) string {
	if strings.TrimSpace(candidate) == "" {
		return candidate
	}
	if !exists(candidate) {
		return candidate
	}

	dir := filepath.Dir(candidate)
	base := filepath.Base(candidate)
	extension := filepath.Ext(base)
	stem := strings.TrimSuffix(base, extension)

	for attempt := 1; attempt <= 10000; attempt++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, attempt, extension))
		if !exists(next) {
			return next
		}
	}

	// Not reachable in practice; a caller that hits this still gets a path that
	// does not collide with the alternative names it was offered.
	return filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, 10001, extension))
}

// Publish copies validatedScratchFile to destPath via a temporary sibling file
// in filepath.Dir(destPath) followed by os.Rename (falling back to a safe copy
// if rename is rejected on a network share), after re-checking
// ValidateOutputPath.
func Publish(validatedScratchFile string, destPath string, inputPaths []string) error {
	source, err := os.Open(validatedScratchFile)
	if err != nil {
		return fmt.Errorf("Could not save the PDF: the temporary copy is missing. Please try merging again. (%v)", err)
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("Could not save the PDF: the temporary copy is missing or unreadable. Please try merging again.")
	}

	// The destination is checked before anything is created next to it.
	if err := ValidateOutputPath(destPath, inputPaths); err != nil {
		return err
	}

	// Publishing onto the scratch file itself is a no-op, not a failure.
	if same, sameErr := SameFile(validatedScratchFile, destPath); sameErr == nil && same {
		return nil
	}

	destinationDir := filepath.Dir(destPath)
	scratchCopy, err := os.CreateTemp(destinationDir, "."+filepath.Base(destPath)+".*.tmp")
	if err != nil {
		return fmt.Errorf("Could not save the PDF to that folder. Please choose a different folder. (%v)", err)
	}
	scratchCopyPath := scratchCopy.Name()
	published := false
	defer func() {
		scratchCopy.Close()
		if !published {
			os.Remove(scratchCopyPath)
		}
	}()

	if _, err := io.Copy(scratchCopy, source); err != nil {
		return fmt.Errorf("Could not save the PDF to that folder. Please choose a different folder. (%v)", err)
	}
	if err := scratchCopy.Sync(); err != nil {
		return fmt.Errorf("Could not finish writing the PDF. Please try again. (%v)", err)
	}
	// os.CreateTemp creates 0600; a saved PDF should be readable like any other
	// document the user owns.
	if err := scratchCopy.Chmod(0o644); err != nil {
		return fmt.Errorf("Could not finish writing the PDF. Please try again. (%v)", err)
	}
	if err := scratchCopy.Close(); err != nil {
		return fmt.Errorf("Could not finish writing the PDF. Please try again. (%v)", err)
	}

	// Re-check immediately before the destination is replaced: the guarantee has
	// to hold at the moment of the write, not only when the job started.
	if err := ValidateOutputPath(destPath, inputPaths); err != nil {
		return err
	}

	destExisted := exists(destPath)

	if err := renameFile(scratchCopyPath, destPath); err == nil {
		published = true
		return nil
	}

	// os.Rename is refused on some network shares. Fall back to copying the
	// already-flushed scratch copy into place so the destination still ends up
	// complete.
	if err := copyIntoPlace(scratchCopyPath, destPath); err != nil {
		if !destExisted {
			os.Remove(destPath)
		}
		return fmt.Errorf("Could not save the PDF as %q. Please choose a different file name. (%v)", filepath.Base(destPath), err)
	}
	// A rename consumes the temporary sibling, a copy does not: remove it so
	// no stray file is left in the destination folder.
	os.Remove(scratchCopyPath)
	published = true
	return nil
}

// canonicalise returns the absolute, symlink-resolved form of path. When the
// path does not exist the parent folder is resolved instead, which still
// catches a destination reached through a symlinked folder (for example
// /tmp -> /private/tmp on macOS).
func canonicalise(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	absolute = filepath.Clean(absolute)

	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		return filepath.Clean(resolved), nil
	}
	if resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(absolute)); err == nil {
		return filepath.Join(resolvedParent, filepath.Base(absolute)), nil
	}

	return absolute, nil
}

func equalPath(pathA, pathB string) bool {
	if foldCase {
		return strings.EqualFold(pathA, pathB)
	}
	return pathA == pathB
}

// exists reports whether anything, including a dangling symlink, occupies path.
// A name that already has a dangling symlink on it must not be offered as free.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// copyIntoPlace writes sourcePath's bytes over destPath. Used only when
// os.Rename cannot move a file within the destination folder.
func copyIntoPlace(sourcePath string, destPath string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer source.Close()

	destination, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	if _, err := io.Copy(destination, source); err != nil {
		destination.Close()
		return err
	}
	if err := destination.Sync(); err != nil {
		destination.Close()
		return err
	}

	return destination.Close()
}
