package change

import "io/fs"

// Access follows from the directory on Windows: Program Files and ProgramData
// hand their permissions down to what is created in them.

func checkDir(string) error { return nil }

func wrongAccess(fs.FileInfo) string { return "" }
