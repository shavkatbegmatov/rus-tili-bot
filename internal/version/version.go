package version

// Commit is injected at build time via -ldflags "-X rus_tili_bot/internal/version.Commit=<sha>".
var Commit = "dev"
