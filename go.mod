package main

import (
	"bufio"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	toolkitName    = "G1R CharacterDefinition Toolkit"
	toolkitVersion = "1.0.0"
)

//go:embed assets/harvester/*
var embeddedAssets embed.FS

var stdin = bufio.NewReader(os.Stdin)

func main() {
	if len(os.Args) > 1 {
		if err := runArgs(os.Args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "\nERROR: %v\n", err)
			os.Exit(1)
		}
		return
	}
	interactiveMenu()
}

func runArgs(args []string) error {
	cmd := strings.ToLower(strings.TrimSpace(args[0]))
	switch cmd {
	case "install":
		var path, registry string
		if len(args) > 1 {
			path = args[1]
		}
		if len(args) > 2 {
			registry = args[2]
		}
		mods, err := resolveModsPath(path)
		if err != nil {
			return err
		}
		return installHarvester(mods, registry, false)
	case "registry":
		if len(args) < 2 {
			return errors.New("usage: registry <UE4SS_ObjectDump.txt> [output folder]")
		}
		out := ""
		if len(args) > 2 {
			out = args[2]
		}
		result, err := buildRegistry(args[1], out)
		if err != nil {
			return err
		}
		fmt.Printf("Registry created: %s\nDefinitions: %d\n", result.RegistryPath, result.Count)
		return nil
	case "process":
		if len(args) < 2 {
			return errors.New("usage: process <G1R_CharacterDefinition_Harvest.tsv> [output folder]")
		}
		out := ""
		if len(args) > 2 {
			out = args[2]
		}
		result, err := processHarvest(args[1], out)
		if err != nil {
			return err
		}
		printProcessResult(result)
		return nil
	case "verify":
		if len(args) < 2 {
			return errors.New("usage: verify <G1R_CharacterDefinition_Harvest.tsv>")
		}
		report, err := parseHarvest(args[1])
		if err != nil {
			return err
		}
		printValidation(report)
		return nil
	case "help", "--help", "-h", "/?":
		printHelp()
		return nil
	}

	// Drag-and-drop convenience: a lone file path is classified automatically.
	if len(args) == 1 {
		info, err := os.Stat(args[0])
		if err == nil && !info.IsDir() {
			isHarvest, err := looksLikeHarvest(args[0])
			if err != nil {
				return err
			}
			if isHarvest {
				result, err := processHarvest(args[0], "")
				if err != nil {
					return err
				}
				printProcessResult(result)
			} else {
				result, err := buildRegistry(args[0], "")
				if err != nil {
					return err
				}
				fmt.Printf("Registry created: %s\nDefinitions: %d\n", result.RegistryPath, result.Count)
			}
			if runtime.GOOS == "windows" {
				fmt.Print("\nPress Enter to close...")
				_, _ = stdin.ReadString('\n')
			}
			return nil
		}
	}
	return fmt.Errorf("unknown command: %s", args[0])
}

func interactiveMenu() {
	for {
		clearScreen()
		fmt.Printf("%s v%s\n", toolkitName, toolkitVersion)
		fmt.Println(strings.Repeat("=", 50))
		fmt.Println("1. Install or update the UE4SS harvester")
		fmt.Println("2. Build a fresh registry from UE4SS_ObjectDump.txt")
		fmt.Println("3. Process a harvested TSV into a complete database")
		fmt.Println("4. Verify a harvested TSV")
		fmt.Println("5. Show the complete workflow")
		fmt.Println("6. Exit")
		fmt.Print("\nChoose 1-6: ")
		choice := readLine()
		fmt.Println()
		switch strings.TrimSpace(choice) {
		case "1":
			menuInstall()
		case "2":
			menuRegistry()
		case "3":
			menuProcess()
		case "4":
			menuVerify()
		case "5":
			printWorkflow()
			pause()
		case "6", "q", "Q":
			return
		default:
			fmt.Println("Invalid selection.")
			pause()
		}
	}
}

func menuInstall() {
	candidates := findGameModsDirs()
	var input string
	if len(candidates) > 0 {
		fmt.Println("Detected UE4SS Mods folders:")
		for i, p := range candidates {
			fmt.Printf("  %d. %s\n", i+1, p)
		}
		fmt.Println("  0. Enter another path")
		fmt.Print("Selection: ")
		s := readLine()
		n, _ := strconv.Atoi(strings.TrimSpace(s))
		if n >= 1 && n <= len(candidates) {
			input = candidates[n-1]
		}
	}
	if input == "" {
		fmt.Println("Paste the Gothic 1 Remake game folder, Win64 folder, ue4ss folder, or Mods folder.")
		fmt.Print("Path: ")
		input = trimPath(readLine())
	}
	mods, err := resolveModsPath(input)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		pause()
		return
	}

	fmt.Print("Optional fresh DefinitionRegistry.lua path (press Enter to use/preserve the installed registry): ")
	registry := trimPath(readLine())
	if err := installHarvester(mods, registry, true); err != nil {
		fmt.Printf("ERROR: %v\n", err)
	}
	pause()
}

func menuRegistry() {
	fmt.Print("Path to UE4SS_ObjectDump.txt: ")
	input := trimPath(readLine())
	if input == "" {
		fmt.Println("No file selected.")
		pause()
		return
	}
	fmt.Print("Output folder (press Enter to create one beside the dump): ")
	out := trimPath(readLine())
	result, err := buildRegistry(input, out)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		pause()
		return
	}
	fmt.Printf("\nCreated registry with %d definitions:\n%s\n", result.Count, result.RegistryPath)

	fmt.Print("Install this registry into the harvester now? [y/N]: ")
	if yes(readLine()) {
		candidates := findGameModsDirs()
		var mods string
		if len(candidates) == 1 {
			mods = candidates[0]
		}
		if mods == "" {
			fmt.Print("Paste the game/Win64/ue4ss/Mods path: ")
			mods, err = resolveModsPath(trimPath(readLine()))
			if err != nil {
				fmt.Printf("ERROR: %v\n", err)
				pause()
				return
			}
		}
		if err := installHarvester(mods, result.RegistryPath, true); err != nil {
			fmt.Printf("ERROR: %v\n", err)
		}
	}
	pause()
}

func menuProcess() {
	fmt.Print("Path to G1R_CharacterDefinition_Harvest.tsv: ")
	input := trimPath(readLine())
	if input == "" {
		fmt.Println("No file selected.")
		pause()
		return
	}
	fmt.Print("Output parent folder (press Enter to create beside the TSV): ")
	out := trimPath(readLine())
	fmt.Println("\nProcessing. This may take a few seconds...")
	result, err := processHarvest(input, out)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		pause()
		return
	}
	printProcessResult(result)
	pause()
}

func menuVerify() {
	fmt.Print("Path to G1R_CharacterDefinition_Harvest.tsv: ")
	input := trimPath(readLine())
	report, err := parseHarvest(input)
	if err != nil {
		fmt.Printf("ERROR: %v\n", err)
		pause()
		return
	}
	printValidation(report)
	pause()
}

func printHelp() {
	fmt.Printf(`%s v%s

Commands:
  install [game-or-Mods-path] [DefinitionRegistry.lua]
  registry <UE4SS_ObjectDump.txt> [output-folder]
  process <G1R_CharacterDefinition_Harvest.tsv> [output-folder]
  verify <G1R_CharacterDefinition_Harvest.tsv>

A TSV or object-dump text file may also be dragged directly onto the executable.
`, toolkitName, toolkitVersion)
}

func printWorkflow() {
	fmt.Println(`COMPLETE WORKFLOW

1. Install UE4SS for Gothic 1 Remake.
2. Run this toolkit and choose "Install or update the UE4SS harvester."
3. Optional after a game update: create a fresh UE4SS object dump, then use
   "Build a fresh registry" and install the generated DefinitionRegistry.lua.
4. Launch Gothic 1 Remake and load any save.
5. Wait until UE4SS.log contains the harvester's COMPLETE line.
6. Close the game. Saving is not required.
7. The raw TSV is in:
   ue4ss\Mods\G1R_CharacterDefinitionHarvester\G1R_CharacterDefinition_Harvest.tsv
8. Run this toolkit and choose "Process a harvested TSV."
9. The toolkit creates CSV, JSON, Lua, HTML, XLSX, validation, checksums,
   an archived ZIP, and a copy of the read-only harvester.

The harvester reads CharacterDefinition default objects only. It does not
intentionally modify live actors, attributes, or save data.`)
}

func installHarvester(modsPath, registryPath string, verbose bool) error {
	modsPath = filepath.Clean(modsPath)
	if stat, err := os.Stat(modsPath); err != nil || !stat.IsDir() {
		return fmt.Errorf("UE4SS Mods folder not found: %s", modsPath)
	}
	modDir := filepath.Join(modsPath, "G1R_CharacterDefinitionHarvester")
	scriptsDir := filepath.Join(modDir, "Scripts")
	if err := os.MkdirAll(scriptsDir, 0755); err != nil {
		return err
	}

	mainBytes, err := embeddedAssets.ReadFile("assets/harvester/main.lua")
	if err != nil {
		return err
	}
	enabledBytes, err := embeddedAssets.ReadFile("assets/harvester/enabled.txt")
	if err != nil {
		return err
	}

	mainPath := filepath.Join(scriptsDir, "main.lua")
	if err := backupIfExists(mainPath); err != nil {
		return err
	}
	if err := os.WriteFile(mainPath, mainBytes, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(modDir, "enabled.txt"), enabledBytes, 0644); err != nil {
		return err
	}

	registryDest := filepath.Join(scriptsDir, "DefinitionRegistry.lua")
	if registryPath != "" {
		data, err := os.ReadFile(registryPath)
		if err != nil {
			return fmt.Errorf("reading registry: %w", err)
		}
		if !bytesContainRegistry(data) {
			return errors.New("the selected file does not look like DefinitionRegistry.lua")
		}
		if err := backupIfExists(registryDest); err != nil {
			return err
		}
		if err := os.WriteFile(registryDest, data, 0644); err != nil {
			return err
		}
	} else if _, err := os.Stat(registryDest); os.IsNotExist(err) {
		data, err := embeddedAssets.ReadFile("assets/harvester/DefinitionRegistry.lua")
		if err != nil {
			return err
		}
		if err := os.WriteFile(registryDest, data, 0644); err != nil {
			return err
		}
	}

	readme := `G1R CharacterDefinition Harvester

Installed by G1R CharacterDefinition Toolkit.

1. Launch Gothic 1 Remake and load any save.
2. Wait for UE4SS.log to report COMPLETE.
3. Close the game; saving is not required.
4. Process G1R_CharacterDefinition_Harvest.tsv with the toolkit.

This harvester is read-only and does not intentionally modify actors or saves.
`
	if err := os.WriteFile(filepath.Join(modDir, "README_TOOLKIT.txt"), []byte(readme), 0644); err != nil {
		return err
	}
	if verbose {
		fmt.Printf("\nHarvester installed at:\n%s\n", modDir)
		fmt.Printf("\nOutput will be written to:\n%s\n", filepath.Join(modDir, "G1R_CharacterDefinition_Harvest.tsv"))
	}
	return nil
}

func backupIfExists(path string) error {
	if _, err := os.Stat(path); err == nil {
		backup := path + ".backup_" + time.Now().Format("20060102_150405")
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(backup, data, 0644)
	}
	return nil
}

func bytesContainRegistry(data []byte) bool {
	s := string(data)
	return strings.Contains(s, "return {") && strings.Contains(s, "CharacterDefinition_")
}

func resolveModsPath(input string) (string, error) {
	input = trimPath(input)
	if input == "" {
		candidates := findGameModsDirs()
		if len(candidates) == 1 {
			return candidates[0], nil
		}
		if len(candidates) > 1 {
			return "", errors.New("multiple Gothic installations found; specify a path")
		}
		return "", errors.New("Gothic 1 Remake UE4SS Mods folder was not detected; specify a path")
	}
	p, err := filepath.Abs(input)
	if err == nil {
		input = p
	}
	candidates := []string{
		input,
		filepath.Join(input, "Mods"),
		filepath.Join(input, "ue4ss", "Mods"),
		filepath.Join(input, "G1R", "Binaries", "Win64", "ue4ss", "Mods"),
		filepath.Join(input, "Binaries", "Win64", "ue4ss", "Mods"),
	}
	for _, c := range candidates {
		if strings.EqualFold(filepath.Base(c), "Mods") && strings.EqualFold(filepath.Base(filepath.Dir(c)), "ue4ss") {
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				return filepath.Clean(c), nil
			}
		}
	}
	return "", fmt.Errorf("could not resolve an existing ue4ss\\Mods folder from: %s", input)
}

func findGameModsDirs() []string {
	seen := map[string]bool{}
	var roots []string
	addRoot := func(p string) {
		p = trimPath(p)
		if p == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		key := strings.ToLower(filepath.Clean(p))
		if !seen[key] {
			seen[key] = true
			roots = append(roots, filepath.Clean(p))
		}
	}

	if env := os.Getenv("G1R_TOOLKIT_GAME_DIR"); env != "" {
		addRoot(env)
	}
	if cwd, err := os.Getwd(); err == nil {
		p := cwd
		for i := 0; i < 8; i++ {
			addRoot(p)
			next := filepath.Dir(p)
			if next == p {
				break
			}
			p = next
		}
	}

	if runtime.GOOS == "windows" {
		for _, key := range []string{
			`HKCU\Software\Valve\Steam`,
			`HKLM\SOFTWARE\WOW6432Node\Valve\Steam`,
			`HKLM\SOFTWARE\Valve\Steam`,
		} {
			out, err := exec.Command("reg", "query", key, "/v", "SteamPath").CombinedOutput()
			if err != nil {
				out, _ = exec.Command("reg", "query", key, "/v", "InstallPath").CombinedOutput()
			}
			for _, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(strings.TrimSpace(line))
				if len(fields) >= 3 && (strings.EqualFold(fields[0], "SteamPath") || strings.EqualFold(fields[0], "InstallPath")) {
					addRoot(strings.Join(fields[2:], " "))
				}
			}
		}
		for drive := 'C'; drive <= 'Z'; drive++ {
			addRoot(fmt.Sprintf(`%c:\Steam`, drive))
			addRoot(fmt.Sprintf(`%c:\SteamLibrary`, drive))
		}
	}

	var steamLibraries []string
	libSeen := map[string]bool{}
	addLib := func(p string) {
		key := strings.ToLower(filepath.Clean(p))
		if libSeen[key] {
			return
		}
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			libSeen[key] = true
			steamLibraries = append(steamLibraries, p)
		}
	}
	pathRe := regexp.MustCompile(`(?i)"path"\s+"([^"]+)"`)
	for _, root := range roots {
		addLib(root)
		vdf := filepath.Join(root, "steamapps", "libraryfolders.vdf")
		if data, err := os.ReadFile(vdf); err == nil {
			for _, m := range pathRe.FindAllStringSubmatch(string(data), -1) {
				if len(m) > 1 {
					addLib(strings.ReplaceAll(m[1], `\\`, `\`))
				}
			}
		}
	}

	var result []string
	resultSeen := map[string]bool{}
	candidateNames := []string{"Gothic 1 Remake", "Gothic Remake"}
	for _, lib := range steamLibraries {
		for _, name := range candidateNames {
			candidate := filepath.Join(lib, "steamapps", "common", name, "G1R", "Binaries", "Win64", "ue4ss", "Mods")
			if st, err := os.Stat(candidate); err == nil && st.IsDir() {
				key := strings.ToLower(filepath.Clean(candidate))
				if !resultSeen[key] {
					resultSeen[key] = true
					result = append(result, filepath.Clean(candidate))
				}
			}
		}
	}
	for _, root := range roots {
		if mods, err := resolveModsPathNoDetect(root); err == nil {
			key := strings.ToLower(mods)
			if !resultSeen[key] {
				resultSeen[key] = true
				result = append(result, mods)
			}
		}
	}
	sort.Strings(result)
	return result
}

func resolveModsPathNoDetect(input string) (string, error) {
	candidates := []string{
		input,
		filepath.Join(input, "Mods"),
		filepath.Join(input, "ue4ss", "Mods"),
		filepath.Join(input, "G1R", "Binaries", "Win64", "ue4ss", "Mods"),
		filepath.Join(input, "Binaries", "Win64", "ue4ss", "Mods"),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && st.IsDir() && strings.EqualFold(filepath.Base(c), "Mods") && strings.EqualFold(filepath.Base(filepath.Dir(c)), "ue4ss") {
			return filepath.Clean(c), nil
		}
	}
	return "", errors.New("not found")
}

func looksLikeHarvest(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	buf := make([]byte, 4096)
	n, err := f.Read(buf)
	if err != nil && err != io.EOF {
		return false, err
	}
	s := string(buf[:n])
	return strings.Contains(s, "# G1R CharacterDefinition harvest") || strings.Contains(s, "\nDEF\tCharacterDefinition_"), nil
}

func clearScreen() {
	if runtime.GOOS == "windows" {
		_ = exec.Command("cmd", "/c", "cls").Run()
	} else {
		fmt.Print("\033[2J\033[H")
	}
}
func readLine() string         { s, _ := stdin.ReadString('\n'); return strings.TrimSpace(s) }
func pause()                   { fmt.Print("\nPress Enter to continue..."); _, _ = stdin.ReadString('\n') }
func yes(s string) bool        { s = strings.ToLower(strings.TrimSpace(s)); return s == "y" || s == "yes" }
func trimPath(s string) string { return strings.Trim(strings.TrimSpace(s), "\"") }
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	_, cErr := io.Copy(out, in)
	closeErr := out.Close()
	if cErr != nil {
		return cErr
	}
	return closeErr
}
func copyEmbeddedTree(prefix, dest string) error {
	return fs.WalkDir(embeddedAssets, prefix, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(prefix, path)
		target := filepath.Join(dest, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := embeddedAssets.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0644)
	})
}
