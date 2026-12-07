package config

// Template is written by `storeman config init`.
const Template = `# Storeman configuration
# Every setting is optional; the values shown are the defaults.

[general]
# Worker threads for scanning (0 = automatic, about 4x CPU cores).
threads = 0
# "disk" shows space actually allocated (what you get back);
# "apparent" shows file lengths.
size_mode = "disk"
# Stay on the file system you started scanning (don't wander into mounts).
one_file_system = true

[hunt]
# Where to look for project artifacts like node_modules.
roots = ["~"]
# Extra paths to skip (in addition to built-in ones such as ~/Library).
exclude = []
# Built-in exclusions (~/Library, ~/.Trash, AppData, ...). Set false to scan them.
default_excludes = true
# Only show projects with no activity for at least this long (0 = all).
older_than = "14d"
# Hide projects whose artifacts total less than this.
min_size = "1MiB"
# Built-in rules that are off by default and can be enabled: "dist".
enable_rules = []
disable_rules = []

# Custom artifact rule example:
# [[hunt.rule]]
# id = "my-build"
# ecosystem = "custom"
# names = ["out"]
# parent_markers = ["build.sbt"]
# risk = "safe"            # safe | caution (default: caution)

[sweep]
# Catalog ids to hide (see 'storeman catalog').
disable = []

# Custom location example:
# [[sweep.location]]
# id = "game-captures"
# name = "Game captures"
# paths = ["~/Videos/Captures"]
# children = true
# min_age = "90d"
# risk = "caution"          # safe | caution | info (default: caution)

[explore]
# Files smaller than this are summarized per folder to save memory.
small_file_threshold = "1MiB"
`
