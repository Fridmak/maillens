// Package platform contains the operating-system integration of MailLens.
//
// It provides a single-run lock file and the Windows Startup-folder shortcut.
// All paths are built with path/filepath, and every external command goes
// through an injectable runner, so the package is testable without Windows
// APIs and without a real PowerShell process.
package platform
