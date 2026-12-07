package catalog

import (
	"context"
	"strings"
	"time"

	"github.com/owenqwenstarsky/storeman/internal/clean"
	"github.com/owenqwenstarsky/storeman/internal/format"
	"github.com/owenqwenstarsky/storeman/internal/safety"
)

const day = 24 * time.Hour

func cmd(name string, args ...string) *clean.Command {
	return &clean.Command{Name: name, Args: args, Timeout: 10 * time.Minute}
}

// Builtin returns the built-in catalog for all operating systems.
func Builtin() []Location {
	return []Location{
		// --- Package manager caches -------------------------------------
		{ID: "npm-cache", Name: "npm cache", Category: CatPackages,
			Description: "Downloaded npm packages; re-fetched on demand.",
			Paths:       Paths{"darwin": {"{home}/.npm/_cacache"}, "linux": {"{home}/.npm/_cacache"}, "windows": {"{localappdata}/npm-cache/_cacache"}},
			Native:      cmd("npm", "cache", "clean", "--force")},
		{ID: "yarn-cache", Name: "Yarn cache", Category: CatPackages,
			Description: "Yarn v1 global cache.",
			Lookup:      []string{"yarn", "cache", "dir"},
			Paths:       Paths{"darwin": {"{cache}/Yarn"}, "linux": {"{xdgcache}/yarn"}, "windows": {"{localappdata}/Yarn/Cache"}},
			Native:      cmd("yarn", "cache", "clean")},
		{ID: "yarn-berry-cache", Name: "Yarn Berry cache", Category: CatPackages,
			Description: "Yarn v2+ global mirror.",
			Paths:       Paths{"*": {"{home}/.yarn/berry/cache"}}},
		{ID: "pnpm-store", Name: "pnpm store", Category: CatPackages,
			Description: "Content-addressed store shared by pnpm projects. `pnpm store prune` removes only unreferenced packages.",
			Lookup:      []string{"pnpm", "store", "path"},
			Paths:       Paths{"darwin": {"{home}/Library/pnpm/store"}, "linux": {"{data}/pnpm/store"}, "windows": {"{localappdata}/pnpm/store"}},
			Native:      cmd("pnpm", "store", "prune"), UpTo: true},
		{ID: "bun-cache", Name: "Bun cache", Category: CatPackages,
			Description: "Bun's global install cache.",
			Paths:       Paths{"*": {"{home}/.bun/install/cache"}},
			Native:      cmd("bun", "pm", "cache", "rm")},
		{ID: "deno-cache", Name: "Deno cache", Category: CatPackages,
			Description: "Deno's module and compile cache.",
			Paths:       Paths{"darwin": {"{cache}/deno"}, "linux": {"{xdgcache}/deno"}, "windows": {"{localappdata}/deno"}}},
		{ID: "pip-cache", Name: "pip cache", Category: CatPackages,
			Description: "Downloaded wheels and HTTP cache for pip.",
			Paths:       Paths{"darwin": {"{cache}/pip"}, "linux": {"{xdgcache}/pip"}, "windows": {"{localappdata}/pip/Cache"}}},
		{ID: "uv-cache", Name: "uv cache", Category: CatPackages,
			Description: "uv's package cache.",
			Lookup:      []string{"uv", "cache", "dir"},
			Paths:       Paths{"darwin": {"{xdgcache}/uv"}, "linux": {"{xdgcache}/uv"}, "windows": {"{localappdata}/uv/cache"}},
			Native:      cmd("uv", "cache", "clean")},
		{ID: "poetry-cache", Name: "Poetry cache", Category: CatPackages,
			Description: "Poetry's package and artifact cache.",
			Paths:       Paths{"darwin": {"{cache}/pypoetry"}, "linux": {"{xdgcache}/pypoetry"}, "windows": {"{localappdata}/pypoetry/Cache"}}},
		{ID: "conda-pkgs", Name: "Conda package cache", Category: CatPackages,
			Description: "Downloaded conda packages and tarballs.",
			Paths: Paths{"*": {"{home}/miniconda3/pkgs", "{home}/anaconda3/pkgs", "{home}/miniforge3/pkgs",
				"{home}/mambaforge/pkgs", "{home}/opt/miniconda3/pkgs", "{home}/opt/anaconda3/pkgs"}},
			Native: cmd("conda", "clean", "--all", "--yes")},
		{ID: "cargo-registry", Name: "Cargo registry & git cache", Category: CatPackages,
			Description: "Downloaded crates and git dependencies; re-fetched by cargo.",
			Paths: Paths{"*": {"{home}/.cargo/registry/cache", "{home}/.cargo/registry/src",
				"{home}/.cargo/git/checkouts", "{home}/.cargo/git/db"}}},
		{ID: "go-modcache", Name: "Go module cache", Category: CatPackages,
			Description: "Downloaded Go modules.",
			Lookup:      []string{"go", "env", "GOMODCACHE"},
			Paths:       Paths{"*": {"{home}/go/pkg/mod"}},
			Native:      cmd("go", "clean", "-modcache")},
		{ID: "go-buildcache", Name: "Go build cache", Category: CatPackages,
			Description: "Compiled Go packages and test results.",
			Lookup:      []string{"go", "env", "GOCACHE"},
			Paths:       Paths{"darwin": {"{cache}/go-build"}, "linux": {"{xdgcache}/go-build"}, "windows": {"{localappdata}/go-build"}},
			Native:      cmd("go", "clean", "-cache")},
		{ID: "gradle-caches", Name: "Gradle caches", Category: CatPackages,
			Description: "Gradle dependency caches and wrapper distributions.",
			Paths:       Paths{"*": {"{home}/.gradle/caches", "{home}/.gradle/wrapper/dists"}}},
		{ID: "maven-repo", Name: "Maven local repository", Category: CatPackages, Risk: safety.Caution,
			Description: "Downloaded Maven artifacts. May contain locally installed artifacts that cannot be re-downloaded.",
			Paths:       Paths{"*": {"{home}/.m2/repository"}}},
		{ID: "nuget-packages", Name: "NuGet packages", Category: CatPackages,
			Description: "Global NuGet package folder.",
			Paths:       Paths{"*": {"{home}/.nuget/packages"}},
			Native:      cmd("dotnet", "nuget", "locals", "all", "--clear")},
		{ID: "cocoapods-cache", Name: "CocoaPods cache", Category: CatPackages,
			Description: "Downloaded pod sources.",
			Paths:       Paths{"darwin": {"{cache}/CocoaPods"}},
			Native:      cmd("pod", "cache", "clean", "--all")},
		{ID: "homebrew-cache", Name: "Homebrew cache", Category: CatPackages,
			Description: "Downloaded bottles and old versions. `brew cleanup` also removes outdated installs.",
			Lookup:      []string{"brew", "--cache"},
			Paths:       Paths{"darwin": {"{cache}/Homebrew"}, "linux": {"{xdgcache}/Homebrew"}},
			Native:      cmd("brew", "cleanup", "-s", "--prune=all"), UpTo: true},
		{ID: "composer-cache", Name: "Composer cache", Category: CatPackages,
			Description: "PHP Composer download cache.",
			Paths:       Paths{"darwin": {"{cache}/composer"}, "linux": {"{xdgcache}/composer"}, "windows": {"{localappdata}/Composer"}}},
		{ID: "jvm-coursier-ivy", Name: "Coursier / Ivy cache", Category: CatPackages,
			Description: "Scala/sbt dependency caches.",
			Paths:       Paths{"*": {"{home}/.ivy2/cache"}, "darwin": {"{cache}/Coursier"}, "linux": {"{xdgcache}/coursier"}, "windows": {"{localappdata}/Coursier/Cache"}}},
		{ID: "node-gyp-cache", Name: "node-gyp headers", Category: CatPackages,
			Description: "Node.js headers downloaded for native addon builds.",
			Paths:       Paths{"darwin": {"{cache}/node-gyp"}, "linux": {"{xdgcache}/node-gyp"}, "windows": {"{localappdata}/node-gyp/Cache"}}},
		{ID: "electron-cache", Name: "Electron download cache", Category: CatPackages,
			Description: "Electron binaries downloaded by electron / electron-builder.",
			Paths: Paths{"darwin": {"{cache}/electron", "{cache}/electron-builder"}, "linux": {"{xdgcache}/electron", "{xdgcache}/electron-builder"},
				"windows": {"{localappdata}/electron/Cache", "{localappdata}/electron-builder/Cache"}}},

		// --- Developer tools --------------------------------------------
		{ID: "playwright-browsers", Name: "Playwright browsers", Category: CatDevTools, Risk: safety.Caution, Children: true,
			Description: "Browser builds downloaded by Playwright; old versions pile up.",
			Paths:       Paths{"darwin": {"{cache}/ms-playwright"}, "linux": {"{xdgcache}/ms-playwright"}, "windows": {"{localappdata}/ms-playwright"}}},
		{ID: "puppeteer-browsers", Name: "Puppeteer browsers", Category: CatDevTools, Risk: safety.Caution, Children: true,
			Description: "Chrome builds downloaded by Puppeteer.",
			Paths:       Paths{"*": {"{xdgcache}/puppeteer"}}},
		{ID: "cypress-binaries", Name: "Cypress binaries", Category: CatDevTools, Risk: safety.Caution, Children: true,
			Description: "Cypress app versions.",
			Paths:       Paths{"darwin": {"{cache}/Cypress"}, "linux": {"{xdgcache}/Cypress"}, "windows": {"{localappdata}/Cypress/Cache"}}},
		{ID: "jetbrains-caches", Name: "JetBrains IDE caches", Category: CatDevTools, Children: true,
			Description: "Index and cache folders per IDE version; old versions are safe to remove. IDEs re-index on next launch.",
			Paths:       Paths{"darwin": {"{cache}/JetBrains"}, "linux": {"{xdgcache}/JetBrains"}, "windows": {"{localappdata}/JetBrains"}}},
		{ID: "vscode-caches", Name: "VS Code-family caches", Category: CatDevTools,
			Description: "Cached builds and extension downloads for VS Code, Cursor, Windsurf and VSCodium. Quit the editor first.",
			Paths: Paths{"*": {
				"{config}/Code/CachedData", "{config}/Code/CachedExtensionVSIXs", "{config}/Code - Insiders/CachedData",
				"{config}/Cursor/CachedData", "{config}/Cursor/CachedExtensionVSIXs", "{config}/Windsurf/CachedData",
				"{config}/VSCodium/CachedData",
			}}},
		{ID: "android-system-images", Name: "Android emulator system images", Category: CatDevTools, Risk: safety.Caution, Children: true,
			Description: "Emulator images per API level; re-downloadable via the SDK manager.",
			Paths: Paths{"darwin": {"{home}/Library/Android/sdk/system-images"}, "linux": {"{home}/Android/Sdk/system-images"},
				"windows": {"{localappdata}/Android/Sdk/system-images"}}},
		{ID: "android-avd", Name: "Android virtual devices", Category: CatDevTools, Risk: safety.Caution, Children: true,
			ChildGlob:   []string{"*.avd"},
			Description: "Emulator devices including their data.",
			Paths:       Paths{"*": {"{home}/.android/avd"}}},
		{ID: "vagrant-boxes", Name: "Vagrant boxes", Category: CatDevTools, Risk: safety.Caution, Children: true,
			Description: "Downloaded Vagrant base boxes.",
			Paths:       Paths{"*": {"{home}/.vagrant.d/boxes"}}},

		// --- Xcode & simulators -----------------------------------------
		{ID: "xcode-deriveddata", Name: "Xcode DerivedData", Category: CatXcode, Children: true,
			Description: "Build products and indexes; Xcode rebuilds them.",
			Paths:       Paths{"darwin": {"{home}/Library/Developer/Xcode/DerivedData"}}},
		{ID: "xcode-archives", Name: "Xcode Archives", Category: CatXcode, Risk: safety.Caution, Children: true,
			Description: "App archives including dSYMs needed to symbolicate crash reports of shipped builds.",
			Paths:       Paths{"darwin": {"{home}/Library/Developer/Xcode/Archives"}}},
		{ID: "xcode-device-support", Name: "Device support files", Category: CatXcode, Children: true,
			Description: "Debug symbols copied from each device OS version; re-copied when a device is connected.",
			Paths: Paths{"darwin": {"{home}/Library/Developer/Xcode/iOS DeviceSupport", "{home}/Library/Developer/Xcode/watchOS DeviceSupport",
				"{home}/Library/Developer/Xcode/tvOS DeviceSupport", "{home}/Library/Developer/Xcode/visionOS DeviceSupport"}}},
		{ID: "xcode-previews", Name: "SwiftUI previews", Category: CatXcode,
			Description: "Preview simulator data.",
			Paths:       Paths{"darwin": {"{home}/Library/Developer/Xcode/UserData/Previews"}}},
		{ID: "simulators-unavailable", Name: "Unavailable simulators", Category: CatXcode,
			Description: "Simulator devices whose runtime is no longer installed. Size shown is all simulator devices.",
			Paths:       Paths{"darwin": {"{home}/Library/Developer/CoreSimulator/Devices"}},
			Native:      cmd("xcrun", "simctl", "delete", "unavailable"), NoFallback: true, UpTo: true},
		{ID: "simulator-caches", Name: "Simulator caches", Category: CatXcode,
			Description: "CoreSimulator dyld and other caches.",
			Paths:       Paths{"darwin": {"{home}/Library/Developer/CoreSimulator/Caches"}}},

		// --- Toolchains & SDKs ------------------------------------------
		{ID: "nvm-versions", Name: "nvm Node versions", Category: CatToolchains, Risk: safety.Caution, Children: true,
			Description: "Installed Node.js versions.",
			Paths:       Paths{"*": {"{home}/.nvm/versions/node"}, "windows": {"{appdata}/nvm"}},
			ChildGlob:   []string{"v*"}},
		{ID: "fnm-versions", Name: "fnm Node versions", Category: CatToolchains, Risk: safety.Caution, Children: true,
			Description: "Node.js versions installed by fnm.",
			Paths: Paths{"darwin": {"{home}/Library/Application Support/fnm/node-versions"}, "linux": {"{data}/fnm/node-versions"},
				"windows": {"{appdata}/fnm/node-versions"}}},
		{ID: "rustup-toolchains", Name: "Rust toolchains", Category: CatToolchains, Risk: safety.Caution, Children: true,
			Description: "Installed rustup toolchains.",
			Paths:       Paths{"*": {"{home}/.rustup/toolchains"}},
			ChildNative: cmd("rustup", "toolchain", "uninstall", "{name}")},
		{ID: "pyenv-versions", Name: "pyenv Python versions", Category: CatToolchains, Risk: safety.Caution, Children: true,
			Description: "Python versions installed by pyenv.",
			Paths:       Paths{"darwin": {"{home}/.pyenv/versions"}, "linux": {"{home}/.pyenv/versions"}},
			ChildNative: cmd("pyenv", "uninstall", "-f", "{name}")},
		{ID: "rbenv-versions", Name: "rbenv Ruby versions", Category: CatToolchains, Risk: safety.Caution, Children: true,
			Description: "Ruby versions installed by rbenv.",
			Paths:       Paths{"darwin": {"{home}/.rbenv/versions"}, "linux": {"{home}/.rbenv/versions"}}},

		// --- AI models --------------------------------------------------
		{ID: "huggingface-hub", Name: "Hugging Face cache", Category: CatAI, Risk: safety.Caution, Children: true,
			ChildGlob:   []string{"models--*", "datasets--*", "spaces--*"},
			Description: "Downloaded models and datasets; re-downloaded on next use.",
			Paths:       Paths{"*": {"{hfhub}"}}},
		{ID: "ollama-models", Name: "Ollama models", Category: CatAI, Risk: safety.Info,
			Description: "Models are stored as shared blobs; remove them through Ollama.",
			Hint:        "ollama list   then   ollama rm <model>",
			Paths:       Paths{"*": {"{home}/.ollama/models"}, "linux": {"/usr/share/ollama/.ollama/models"}}},
		{ID: "lmstudio-models", Name: "LM Studio models", Category: CatAI, Risk: safety.Caution, Children: true,
			Description: "Downloaded models, grouped by publisher.",
			Paths:       Paths{"*": {"{home}/.lmstudio/models", "{home}/.cache/lm-studio/models"}}},
		{ID: "torch-hub", Name: "PyTorch Hub cache", Category: CatAI, Risk: safety.Caution,
			Description: "Downloaded PyTorch Hub models and checkpoints.",
			Paths:       Paths{"*": {"{xdgcache}/torch/hub"}}},
		{ID: "whisper-models", Name: "Whisper models", Category: CatAI, Risk: safety.Caution,
			Description: "OpenAI Whisper model downloads.",
			Paths:       Paths{"*": {"{xdgcache}/whisper"}}},

		// --- Containers & VMs -------------------------------------------
		{ID: "docker", Name: "Docker unused data", Category: CatContainers, Risk: safety.Caution,
			Description: "Stopped containers, unused networks, dangling images and build cache (volumes are kept). Size is Docker's reclaimable estimate.",
			RequireTool: "docker", NoPath: true,
			Paths: Paths{"*": nil},
			Native: &clean.Command{Name: "docker", Args: []string{"system", "prune", "-f"}, Timeout: 30 * time.Minute,
				Check: []string{"docker", "info"}, CheckHint: "Docker isn't running. Start Docker Desktop (or the daemon) and try again."},
			NoFallback: true, Estimate: dockerReclaimable},
		{ID: "podman", Name: "Podman unused data", Category: CatContainers, Risk: safety.Caution,
			Description: "Stopped containers, dangling images and build cache.",
			RequireTool: "podman", NoPath: true, Paths: Paths{"*": nil},
			Native:     &clean.Command{Name: "podman", Args: []string{"system", "prune", "-f"}, Timeout: 30 * time.Minute},
			NoFallback: true},
		{ID: "docker-wsl-disk", Name: "Docker Desktop virtual disk", Category: CatContainers, Risk: safety.Info,
			Description: "Docker's WSL2 disk image. It does not shrink automatically after pruning.",
			Hint:        "docker system prune; wsl --shutdown; then compact the .vhdx with Optimize-VHD -Mode Full or diskpart `compact vdisk`",
			Paths:       Paths{"windows": {"{localappdata}/Docker/wsl/*/ext4.vhdx", "{localappdata}/Docker/wsl/disk/docker_data.vhdx"}}},
		{ID: "wsl-distros", Name: "WSL distro disks", Category: CatContainers, Risk: safety.Info,
			Description: "Virtual disks of installed WSL distributions; they grow but never shrink on their own.",
			Hint:        "wsl --shutdown; then compact the .vhdx with Optimize-VHD -Mode Full, or `wsl --manage <distro> --set-sparse true`",
			Paths:       Paths{"windows": {"{localappdata}/Packages/*/LocalState/ext4.vhdx", "{localappdata}/wsl/*/ext4.vhdx"}}},
		{ID: "docker-desktop-disk", Name: "Docker Desktop disk image", Category: CatContainers, Risk: safety.Info,
			Description: "Docker Desktop's VM disk. Prune Docker data instead of deleting this file.",
			Hint:        "Use the \"Docker unused data\" item, or Docker Desktop → Troubleshoot → Clean / Purge data",
			Paths:       Paths{"darwin": {"{home}/Library/Containers/com.docker.docker/Data/vms/0/data/Docker.raw"}}},

		// --- App caches -------------------------------------------------
		{ID: "user-caches", Name: "Application caches", Category: CatAppCaches, Children: true, Generic: true, Risk: safety.Caution,
			Description: "Per-app cache folders. Apps rebuild them; quit an app before clearing its cache.",
			Paths:       Paths{"darwin": {"{cache}"}, "linux": {"{xdgcache}"}}},
		{ID: "electron-app-caches", Name: "Electron app caches", Category: CatAppCaches, Risk: safety.Caution,
			Description: "HTTP, code and GPU caches of Electron apps (Slack, Discord, Teams, Spotify, ...). Quit the app first.",
			Paths: Paths{"*": {
				"{config}/*/Cache", "{config}/*/Code Cache", "{config}/*/GPUCache", "{config}/*/DawnCache",
				"{config}/*/DawnGraphiteCache", "{config}/*/DawnWebGPUCache", "{config}/*/Service Worker/CacheStorage",
			}}},
		{ID: "windows-inetcache", Name: "Internet cache", Category: CatAppCaches,
			Description: "WinINet cache used by Windows components and older apps.",
			Paths:       Paths{"windows": {"{localappdata}/Microsoft/Windows/INetCache"}}},
		{ID: "windows-shader-caches", Name: "GPU shader caches", Category: CatAppCaches,
			Description: "DirectX and GPU driver shader caches; rebuilt on demand (games may stutter briefly).",
			Paths: Paths{"windows": {"{localappdata}/D3DSCache", "{localappdata}/NVIDIA/DXCache", "{localappdata}/NVIDIA/GLCache",
				"{localappdata}/AMD/DxCache", "{localappdata}/AMD/DxcCache", "{localappdata}/AMD/VkCache", "{localappdata}/Intel/ShaderCache"}}},

		// --- Browsers ---------------------------------------------------
		{ID: "browser-caches", Name: "Browser caches", Category: CatBrowsers, Risk: safety.Caution,
			Description: "Chrome, Edge, Brave and Firefox HTTP caches. Close the browser first.",
			Paths: Paths{"windows": {
				"{localappdata}/Google/Chrome/User Data/*/Cache", "{localappdata}/Google/Chrome/User Data/*/Code Cache",
				"{localappdata}/Microsoft/Edge/User Data/*/Cache", "{localappdata}/Microsoft/Edge/User Data/*/Code Cache",
				"{localappdata}/BraveSoftware/Brave-Browser/User Data/*/Cache", "{localappdata}/Mozilla/Firefox/Profiles/*/cache2",
			}}},

		// --- System & logs ----------------------------------------------
		{ID: "mac-logs", Name: "User logs", Category: CatSystem, Children: true,
			Description: "Application and diagnostic logs.",
			Paths:       Paths{"darwin": {"{home}/Library/Logs"}}},
		{ID: "ios-backups", Name: "iPhone & iPad backups", Category: CatSystem, Risk: safety.Caution, Children: true,
			Description: "Local device backups. Make sure you have another backup (e.g. iCloud) first.",
			Paths:       Paths{"darwin": {"{home}/Library/Application Support/MobileSync/Backup"}}},
		{ID: "mail-downloads", Name: "Mail attachment downloads", Category: CatSystem,
			Description: "Attachments Apple Mail saved when you opened them.",
			Paths:       Paths{"darwin": {"{home}/Library/Containers/com.apple.mail/Data/Library/Mail Downloads"}}},
		{ID: "journald", Name: "systemd journal", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "System logs managed by journald.",
			Hint:        "sudo journalctl --vacuum-time=2weeks",
			Paths:       Paths{"linux": {"/var/log/journal"}}},
		{ID: "apt-cache", Name: "APT package cache", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Downloaded .deb packages.",
			Hint:        "sudo apt-get clean",
			Paths:       Paths{"linux": {"/var/cache/apt/archives"}}},
		{ID: "dnf-cache", Name: "DNF package cache", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Downloaded RPM packages and metadata.",
			Hint:        "sudo dnf clean all",
			Paths:       Paths{"linux": {"/var/cache/dnf"}}},
		{ID: "pacman-cache", Name: "pacman package cache", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Every downloaded package version.",
			Hint:        "sudo paccache -rk1   (from pacman-contrib)",
			Paths:       Paths{"linux": {"/var/cache/pacman/pkg"}}},
		{ID: "snap-revisions", Name: "Snap revisions", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Snap keeps old revisions of each package.",
			Hint:        "snap list --all | grep disabled   then   sudo snap remove <name> --revision=<rev>",
			Paths:       Paths{"linux": {"/var/lib/snapd/snaps"}}},
		{ID: "coredumps", Name: "Core dumps", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Crash core dumps captured by systemd-coredump.",
			Hint:        "coredumpctl list   then   sudo rm /var/lib/systemd/coredump/*",
			Paths:       Paths{"linux": {"/var/lib/systemd/coredump"}}},
		{ID: "flatpak-unused", Name: "Unused Flatpak runtimes", Category: CatSystem, Risk: safety.Caution,
			Description: "Runtimes no longer needed by any installed app. Size shown is all user Flatpak data.",
			Paths:       Paths{"linux": {"{data}/flatpak"}},
			Native:      cmd("flatpak", "uninstall", "--unused", "-y"), NoFallback: true, UpTo: true},
		{ID: "windows-temp", Name: "Temporary files", Category: CatSystem, Children: true, MinAge: day,
			Description: "Your temp folder (items older than a day, to avoid files in use).",
			Paths:       Paths{"windows": {"{localappdata}/Temp"}}},
		{ID: "windows-system-temp", Name: "Windows temp folder", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "System-wide temp files.",
			Hint:        "Run Disk Cleanup (cleanmgr) as administrator",
			Paths:       Paths{"windows": {"{systemroot}/Temp"}}},
		{ID: "windows-crashdumps", Name: "Crash dumps", Category: CatSystem, Children: true,
			Description: "Application crash dumps.",
			Paths:       Paths{"windows": {"{localappdata}/CrashDumps"}}},
		{ID: "windows-wer", Name: "Error reports", Category: CatSystem,
			Description: "Windows Error Reporting archives and queue.",
			Paths:       Paths{"windows": {"{localappdata}/Microsoft/Windows/WER/ReportArchive", "{localappdata}/Microsoft/Windows/WER/ReportQueue"}}},
		{ID: "windows-update-cache", Name: "Windows Update cache", Category: CatSystem, Risk: safety.Info, Admin: true,
			Description: "Downloaded update packages and superseded components.",
			Hint:        "As administrator: Dism.exe /Online /Cleanup-Image /StartComponentCleanup   (or Disk Cleanup → Clean up system files)",
			Paths:       Paths{"windows": {"{systemroot}/SoftwareDistribution/Download"}}},

		// --- Downloads --------------------------------------------------
		{ID: "old-installers", Name: "Old installers & archives", Category: CatDownloads, Risk: safety.Caution, Children: true,
			MinAge: 30 * day,
			ChildGlob: []string{"*.dmg", "*.pkg", "*.iso", "*.xip", "*.msi", "*.exe", "*.msix", "*.appimage", "*.deb", "*.rpm",
				"*.zip", "*.tar.gz", "*.tgz", "*.tar.xz", "*.7z", "*.rar"},
			Description: "Disk images, installers and archives in Downloads older than 30 days.",
			Paths:       Paths{"*": {"{home}/Downloads"}}},

		// --- Trash ------------------------------------------------------
		{ID: "trash", Name: "Trash", Category: CatTrash, Risk: safety.Caution, Children: true, PermanentOnly: true,
			Description: "Items already in the Trash. Removing them is permanent.",
			Paths:       Paths{"darwin": {"{home}/.Trash"}}},
		{ID: "trash", Name: "Trash", Category: CatTrash, Risk: safety.Caution, PermanentOnly: true,
			Description: "Items already in the Trash. Removing them is permanent.",
			Paths:       Paths{"linux": {"{data}/Trash/files", "{data}/Trash/info"}}},
		{ID: "recycle-bin", Name: "Recycle Bin", Category: CatTrash, Risk: safety.Caution, PermanentOnly: true,
			Description: "Items in the Recycle Bin. Emptying it clears the Recycle Bin on all drives; the size shown is the system drive's.",
			Paths:       Paths{"windows": {"{systemdrive}/$Recycle.Bin/{sid}"}},
			// Clear-RecycleBin errors on an already-empty bin, so only call
			// it when there is something to clear, and let real failures
			// surface (no SilentlyContinue).
			Native: cmd("powershell", "-NoProfile", "-NonInteractive", "-Command",
				"if ((New-Object -ComObject Shell.Application).Namespace(10).Items().Count -gt 0) { Clear-RecycleBin -Force -ErrorAction Stop }"),
			NoFallback: true},
	}
}

// dockerReclaimable sums the "Reclaimable" column of `docker system df`.
func dockerReclaimable(ctx context.Context, env Env) (int64, error) {
	if env.Run == nil {
		return 0, nil
	}
	out, err := env.Run(ctx, "docker", []string{"system", "df", "--format", "{{.Reclaimable}}"})
	if err != nil {
		return 0, err
	}
	return parseDockerSizes(out), nil
}

// parseDockerSizes parses lines like "1.2GB (45%)" and returns their sum.
func parseDockerSizes(out string) int64 {
	var total int64
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.IndexByte(line, '('); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		if line == "" {
			continue
		}
		if n, err := format.ParseBytes(line); err == nil {
			total += n
		}
	}
	return total
}
