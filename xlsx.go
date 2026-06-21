package main

import (
	"archive/zip"
	"bufio"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Scalar struct {
	Raw   string
	Value any
	Type  string
}

type Override struct {
	Group     string `json:"group"`
	Attribute string `json:"attribute"`
	Value     any    `json:"value"`
}

type InitialAttribute struct {
	Index string `json:"index"`
	Class string `json:"class"`
}

type Definition struct {
	Name              string
	FullName          string
	SpeciesRaw        string
	CharacterTypeRaw  string
	SizeGroupRaw      string
	CanAttack         *bool
	Persistent        *bool
	Attributes        map[string]Scalar
	AttributeOrder    []string
	DifficultyValues  []Override
	TagValues         []Override
	InitialAttributes []InitialAttribute
	SawEnd            bool
}

type HarvestReport struct {
	SourcePath      string
	HeaderVersion   string
	RegistryCount   int
	RequestedCount  int
	FoundCount      int
	UnresolvedCount int
	PassesCompleted int
	RecordsWritten  int
	Definitions     map[string]*Definition
	DefinitionOrder []string
	Unresolved      []string
	RecordCounts    map[string]int
	Warnings        []string
	ParseErrors     []string
}

type ProcessResult struct {
	OutputDir       string
	ZipPath         string
	Definitions     int
	BaseRecords     int
	Unresolved      int
	ValidationClean bool
}

func parseHarvest(path string) (*HarvestReport, error) {
	path = trimPath(path)
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("opening harvest: %w", err)
	}
	defer f.Close()

	report := &HarvestReport{
		SourcePath:   path,
		Definitions:  map[string]*Definition{},
		RecordCounts: map[string]int{},
	}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 32*1024*1024)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			parseHeaderLine(report, line)
			continue
		}
		fields := strings.Split(line, "\t")
		rec := fields[0]
		report.RecordCounts[rec]++
		require := func(n int) bool {
			if len(fields) < n {
				report.ParseErrors = append(report.ParseErrors, fmt.Sprintf("line %d: %s expected at least %d fields, got %d", lineNo, rec, n, len(fields)))
				return false
			}
			return true
		}
		switch rec {
		case "DEF":
			if !require(8) {
				continue
			}
			name := fields[1]
			d := ensureDefinition(report, name)
			d.FullName = fields[2]
			d.SpeciesRaw = fields[3]
			d.CharacterTypeRaw = fields[4]
			d.SizeGroupRaw = fields[5]
			d.CanAttack = parseBoolPtr(fields[6])
			d.Persistent = parseBoolPtr(fields[7])
		case "BASE":
			if !require(4) {
				continue
			}
			d := ensureDefinition(report, fields[1])
			if _, exists := d.Attributes[fields[2]]; !exists {
				d.AttributeOrder = append(d.AttributeOrder, fields[2])
			}
			d.Attributes[fields[2]] = parseScalar(fields[3])
		case "DIFFICULTY":
			if !require(5) {
				continue
			}
			d := ensureDefinition(report, fields[1])
			d.DifficultyValues = append(d.DifficultyValues, Override{Group: fields[2], Attribute: fields[3], Value: parseScalar(fields[4]).Value})
		case "TAG":
			if !require(5) {
				continue
			}
			d := ensureDefinition(report, fields[1])
			d.TagValues = append(d.TagValues, Override{Group: fields[2], Attribute: fields[3], Value: parseScalar(fields[4]).Value})
		case "INITIAL_ATTRIBUTE":
			if !require(4) {
				continue
			}
			d := ensureDefinition(report, fields[1])
			d.InitialAttributes = append(d.InitialAttributes, InitialAttribute{Index: fields[2], Class: fields[3]})
		case "END":
			if !require(2) {
				continue
			}
			d := ensureDefinition(report, fields[1])
			d.SawEnd = true
		case "UNRESOLVED":
			if !require(2) {
				continue
			}
			report.Unresolved = append(report.Unresolved, fields[1])
		case "BASE_EMPTY", "BASE_UNREADABLE", "DIFFICULTY_EMPTY", "DIFFICULTY_UNREADABLE", "TAG_EMPTY", "TAG_UNREADABLE", "INITIAL_ATTRIBUTE_EMPTY", "INITIAL_ATTRIBUTE_UNREADABLE":
			// Retain count only. These are valid diagnostic records.
		default:
			report.Warnings = append(report.Warnings, fmt.Sprintf("line %d: unknown record type %q", lineNo, rec))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	if report.FoundCount == 0 {
		report.FoundCount = len(report.Definitions)
	}
	if report.UnresolvedCount == 0 {
		report.UnresolvedCount = len(report.Unresolved)
	}
	if report.RegistryCount == 0 {
		report.RegistryCount = report.RequestedCount
	}
	validateHarvest(report)
	return report, nil
}

func parseHeaderLine(r *HarvestReport, line string) {
	body := strings.TrimSpace(strings.TrimPrefix(line, "#"))
	parts := strings.Split(body, "\t")
	if len(parts) < 2 {
		return
	}
	key, val := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	n, _ := strconv.Atoi(val)
	switch key {
	case "version":
		r.HeaderVersion = val
	case "registry_count":
		r.RegistryCount = n
	case "definitions_requested":
		r.RequestedCount = n
	case "definitions_found":
		r.FoundCount = n
	case "definitions_unresolved":
		r.UnresolvedCount = n
	case "passes_completed":
		r.PassesCompleted = n
	case "records_written":
		r.RecordsWritten = n
	}
}

func ensureDefinition(r *HarvestReport, name string) *Definition {
	if d, ok := r.Definitions[name]; ok {
		return d
	}
	d := &Definition{Name: name, Attributes: map[string]Scalar{}}
	r.Definitions[name] = d
	r.DefinitionOrder = append(r.DefinitionOrder, name)
	return d
}

func parseBoolPtr(s string) *bool {
	b, err := strconv.ParseBool(strings.TrimSpace(s))
	if err != nil {
		return nil
	}
	return &b
}

func parseScalar(raw string) Scalar {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(s)
	if lower == "inf" || lower == "+inf" || lower == "-inf" || lower == "nan" {
		return Scalar{Raw: raw, Value: s, Type: "non-finite"}
	}
	if n, err := strconv.ParseFloat(s, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
		if math.Trunc(n) == n && n <= float64(math.MaxInt64) && n >= float64(math.MinInt64) {
			return Scalar{Raw: raw, Value: int64(n), Type: "integer"}
		}
		return Scalar{Raw: raw, Value: n, Type: "number"}
	}
	if b, err := strconv.ParseBool(lower); err == nil {
		return Scalar{Raw: raw, Value: b, Type: "boolean"}
	}
	return Scalar{Raw: raw, Value: raw, Type: "text"}
}

func validateHarvest(r *HarvestReport) {
	if len(r.Definitions) == 0 {
		r.ParseErrors = append(r.ParseErrors, "no DEF/definition records were parsed")
	}
	if r.RegistryCount > 0 && len(r.Definitions) != r.RegistryCount {
		r.Warnings = append(r.Warnings, fmt.Sprintf("registry_count=%d but parsed definitions=%d", r.RegistryCount, len(r.Definitions)))
	}
	if r.FoundCount > 0 && len(r.Definitions) != r.FoundCount {
		r.Warnings = append(r.Warnings, fmt.Sprintf("summary definitions_found=%d but parsed definitions=%d", r.FoundCount, len(r.Definitions)))
	}
	missingEnd := 0
	noBase := 0
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		if !d.SawEnd {
			missingEnd++
		}
		if len(d.Attributes) == 0 {
			noBase++
		}
	}
	if missingEnd > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d definitions have no END record; the TSV may be incomplete", missingEnd))
	}
	if noBase > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d definitions have no BASE attributes", noBase))
	}
	if r.UnresolvedCount > 0 || len(r.Unresolved) > 0 {
		r.Warnings = append(r.Warnings, fmt.Sprintf("%d unresolved definitions", maxInt(r.UnresolvedCount, len(r.Unresolved))))
	}
}

func processHarvest(inputPath, outputParent string) (ProcessResult, error) {
	report, err := parseHarvest(inputPath)
	if err != nil {
		return ProcessResult{}, err
	}
	if len(report.ParseErrors) > 0 {
		return ProcessResult{}, fmt.Errorf("harvest has parse errors; run verify first: %s", report.ParseErrors[0])
	}

	if outputParent == "" {
		outputParent = filepath.Dir(inputPath)
	}
	stamp := time.Now().Format("20060102_150405")
	rootName := "G1R_CharacterDefinition_Database_" + stamp
	root := filepath.Join(outputParent, rootName)
	if err := os.MkdirAll(root, 0755); err != nil {
		return ProcessResult{}, err
	}
	dirs := []string{"data/raw", "data/normalized", "data/json", "data/lua", "tools/G1R_CharacterDefinitionHarvester/Scripts"}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0755); err != nil {
			return ProcessResult{}, err
		}
	}

	if err := copyFile(inputPath, filepath.Join(root, "data", "raw", "G1R_CharacterDefinition_Harvest_RAW.tsv")); err != nil {
		return ProcessResult{}, err
	}
	if err := writeNormalizedOutputs(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeJSON(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeLua(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeHTML(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeWorkbook(filepath.Join(root, "G1R_CharacterDefinition_Database.xlsx"), report); err != nil {
		return ProcessResult{}, fmt.Errorf("creating XLSX: %w", err)
	}
	if err := copyHarvesterIntoRelease(root); err != nil {
		return ProcessResult{}, err
	}
	if err := writeSummaryAndReadme(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeManifest(root, report); err != nil {
		return ProcessResult{}, err
	}
	if err := writeChecksums(root); err != nil {
		return ProcessResult{}, err
	}

	zipPath := root + ".zip"
	if err := zipDirectory(root, zipPath); err != nil {
		return ProcessResult{}, err
	}
	return ProcessResult{OutputDir: root, ZipPath: zipPath, Definitions: len(report.Definitions), BaseRecords: report.RecordCounts["BASE"], Unresolved: maxInt(report.UnresolvedCount, len(report.Unresolved)), ValidationClean: len(report.Warnings) == 0}, nil
}

func writeNormalizedOutputs(root string, r *HarvestReport) error {
	norm := filepath.Join(root, "data", "normalized")
	attrs := allAttributes(r)

	// Definition index.
	rows := [][]string{{"Definition", "DisplayName", "RegistryCategory", "IsTestOrDebug", "IsBaseDefinition"}}
	for _, name := range r.DefinitionOrder {
		rows = append(rows, []string{name, displayName(name), registryCategory(name), boolText(isTestOrDebug(name)), boolText(isBaseDefinition(name))})
	}
	if err := writeCSV(filepath.Join(norm, "G1R_Definition_Index.csv"), rows); err != nil {
		return err
	}

	// Long-form attributes.
	rows = [][]string{{"Definition", "RegistryCategory", "Attribute", "Value", "ValueType"}}
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		order := append([]string(nil), d.AttributeOrder...)
		for _, attr := range order {
			s := d.Attributes[attr]
			rows = append(rows, []string{name, registryCategory(name), attr, scalarString(s.Value), s.Type})
		}
	}
	if err := writeCSV(filepath.Join(norm, "G1R_CharacterAttributes_Long.csv"), rows); err != nil {
		return err
	}

	// Coverage.
	coverage := attributeCoverage(r)
	type pair struct {
		Name  string
		Count int
	}
	var pairs []pair
	for name, count := range coverage {
		pairs = append(pairs, pair{name, count})
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i].Count == pairs[j].Count {
			return pairs[i].Name < pairs[j].Name
		}
		return pairs[i].Count > pairs[j].Count
	})
	rows = [][]string{{"Attribute", "DefinitionsWithAttribute", "CoveragePercent"}}
	for _, p := range pairs {
		rows = append(rows, []string{p.Name, strconv.Itoa(p.Count), fmt.Sprintf("%.4f", 100*float64(p.Count)/float64(len(r.Definitions)))})
	}
	if err := writeCSV(filepath.Join(norm, "G1R_Attribute_Coverage.csv"), rows); err != nil {
		return err
	}

	// Wide normalized table.
	header := []string{"Definition", "DisplayName", "RegistryCategory", "IsTestOrDebug", "IsBaseDefinition", "CanAttack", "Persistent", "FullName", "SpeciesRaw", "CharacterTypeRaw", "SizeGroupRaw", "InitialAttributeClasses"}
	header = append(header, attrs...)
	rows = [][]string{header}
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		row := []string{name, displayName(name), registryCategory(name), boolText(isTestOrDebug(name)), boolText(isBaseDefinition(name)), boolPtrText(d.CanAttack), boolPtrText(d.Persistent), d.FullName, d.SpeciesRaw, d.CharacterTypeRaw, d.SizeGroupRaw, joinInitialClasses(d.InitialAttributes)}
		for _, attr := range attrs {
			if s, ok := d.Attributes[attr]; ok {
				row = append(row, scalarString(s.Value))
			} else {
				row = append(row, "")
			}
		}
		rows = append(rows, row)
	}
	if err := writeCSV(filepath.Join(norm, "G1R_CharacterDefinitions_Normalized.csv"), rows); err != nil {
		return err
	}

	// Overrides and initial classes.
	diffRows := [][]string{{"Definition", "Difficulty", "Attribute", "Value"}}
	tagRows := [][]string{{"Definition", "Tag", "Attribute", "Value"}}
	initRows := [][]string{{"Definition", "Index", "Class"}}
	unresolvedRows := [][]string{{"Definition"}}
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		for _, x := range d.DifficultyValues {
			diffRows = append(diffRows, []string{name, x.Group, x.Attribute, scalarString(x.Value)})
		}
		for _, x := range d.TagValues {
			tagRows = append(tagRows, []string{name, x.Group, x.Attribute, scalarString(x.Value)})
		}
		for _, x := range d.InitialAttributes {
			initRows = append(initRows, []string{name, x.Index, x.Class})
		}
	}
	for _, name := range r.Unresolved {
		unresolvedRows = append(unresolvedRows, []string{name})
	}
	if err := writeCSV(filepath.Join(norm, "G1R_DifficultyOverrides.csv"), diffRows); err != nil {
		return err
	}
	if err := writeCSV(filepath.Join(norm, "G1R_TagOverrides.csv"), tagRows); err != nil {
		return err
	}
	if err := writeCSV(filepath.Join(norm, "G1R_InitialAttributeClasses.csv"), initRows); err != nil {
		return err
	}
	if err := writeCSV(filepath.Join(norm, "G1R_Unresolved.csv"), unresolvedRows); err != nil {
		return err
	}
	return nil
}

func writeCSV(path string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	// UTF-8 BOM improves direct opening in Windows Excel.
	if _, err := f.Write([]byte{0xEF, 0xBB, 0xBF}); err != nil {
		f.Close()
		return err
	}
	w := csv.NewWriter(f)
	w.UseCRLF = true
	if err := w.WriteAll(rows); err != nil {
		f.Close()
		return err
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func writeJSON(root string, r *HarvestReport) error {
	defs := make([]map[string]any, 0, len(r.DefinitionOrder))
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		attrs := map[string]any{}
		for _, attr := range d.AttributeOrder {
			attrs[attr] = d.Attributes[attr].Value
		}
		defs = append(defs, map[string]any{
			"definition":                name,
			"display_name":              displayName(name),
			"registry_category":         registryCategory(name),
			"full_name":                 d.FullName,
			"species_raw":               d.SpeciesRaw,
			"character_type_raw":        d.CharacterTypeRaw,
			"size_group_raw":            d.SizeGroupRaw,
			"can_attack":                ptrValue(d.CanAttack),
			"persistent":                ptrValue(d.Persistent),
			"is_test_or_debug":          isTestOrDebug(name),
			"is_base_definition":        isBaseDefinition(name),
			"attributes":                attrs,
			"initial_attribute_classes": initialClasses(d.InitialAttributes),
			"difficulty_values":         d.DifficultyValues,
			"tag_values":                d.TagValues,
		})
	}
	obj := map[string]any{
		"schema_version":  "1.0.0",
		"generated_at":    time.Now().Format(time.RFC3339),
		"toolkit_version": toolkitVersion,
		"source":          map[string]any{"path": r.SourcePath, "harvester_version": r.HeaderVersion, "registry_count": r.RegistryCount},
		"record_counts":   r.RecordCounts,
		"validation":      map[string]any{"warnings": r.Warnings, "parse_errors": r.ParseErrors, "unresolved": maxInt(r.UnresolvedCount, len(r.Unresolved))},
		"definitions":     defs,
	}
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "data", "json", "G1R_CharacterDefinitions.json"), append(data, '\n'), 0644)
}

func writeLua(root string, r *HarvestReport) error {
	allPath := filepath.Join(root, "data", "lua", "G1R_CharacterDefinitions_AllAttributes.lua")
	combatPath := filepath.Join(root, "data", "lua", "G1R_CharacterCombatDefinitions.lua")
	var all, combat strings.Builder
	all.WriteString("-- Generated by G1R CharacterDefinition Toolkit v" + toolkitVersion + "\n-- Raw definition values; not guaranteed to equal final live difficulty-scaled values.\nreturn {\n")
	combat.WriteString("-- Generated by G1R CharacterDefinition Toolkit v" + toolkitVersion + "\n-- Combat-focused raw definition values.\nreturn {\n")
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		all.WriteString("  [" + luaQuote(name) + "] = {\n")
		all.WriteString("    category = " + luaQuote(registryCategory(name)) + ",\n")
		all.WriteString("    is_test_or_debug = " + strconv.FormatBool(isTestOrDebug(name)) + ",\n")
		all.WriteString("    attributes = {\n")
		for _, attr := range d.AttributeOrder {
			all.WriteString("      [" + luaQuote(attr) + "] = " + luaValue(d.Attributes[attr].Value) + ",\n")
		}
		all.WriteString("    },\n  },\n")

		combat.WriteString("  [" + luaQuote(name) + "] = { category = " + luaQuote(registryCategory(name)) + ", test = " + strconv.FormatBool(isTestOrDebug(name)))
		for _, attr := range combatAttributes() {
			if s, ok := d.Attributes[attr]; ok {
				combat.WriteString(", " + shortAttributeName(attr) + " = " + luaValue(s.Value))
			}
		}
		combat.WriteString(" },\n")
	}
	all.WriteString("}\n")
	combat.WriteString("}\n")
	if err := os.WriteFile(allPath, []byte(all.String()), 0644); err != nil {
		return err
	}
	return os.WriteFile(combatPath, []byte(combat.String()), 0644)
}

func writeHTML(root string, r *HarvestReport) error {
	type row struct {
		Name, Display, Category string
		Test                    bool
		Attributes              map[string]any
	}
	data := make([]row, 0, len(r.DefinitionOrder))
	for _, name := range r.DefinitionOrder {
		d := r.Definitions[name]
		attrs := map[string]any{}
		for _, a := range d.AttributeOrder {
			attrs[a] = d.Attributes[a].Value
		}
		data = append(data, row{name, displayName(name), registryCategory(name), isTestOrDebug(name), attrs})
	}
	j, _ := json.Marshal(data)
	safeJSON := strings.ReplaceAll(string(j), "</script", "<\\/script")
	html := `<!doctype html><html><head><meta charset="utf-8"><title>G1R CharacterDefinition Explorer</title><style>
body{font-family:Segoe UI,Arial,sans-serif;margin:24px;background:#f4f6f8;color:#1f2937}h1{margin-bottom:4px}.sub{color:#52606d;margin-bottom:18px}.bar{display:flex;gap:10px;flex-wrap:wrap;margin-bottom:14px}input,select{padding:9px 11px;border:1px solid #b8c2cc;border-radius:5px;font-size:14px}input{min-width:360px}table{border-collapse:collapse;width:100%;background:#fff;box-shadow:0 1px 4px #0002}th,td{padding:8px 10px;border-bottom:1px solid #e5e7eb;text-align:left}th{position:sticky;top:0;background:#243b53;color:white}tr:hover{background:#eef5ff}.num{text-align:right}.name{font-family:Consolas,monospace;font-size:12px}.details{white-space:pre-wrap;font-family:Consolas,monospace;background:#102a43;color:#e6edf3;padding:14px;border-radius:6px;max-height:420px;overflow:auto;margin-top:14px}.hidden{display:none}.count{font-weight:600;margin-left:auto;padding:9px}</style></head><body>
<h1>Gothic 1 Remake CharacterDefinition Explorer</h1><div class="sub">Raw CharacterDefinition values. These are not guaranteed to equal final live difficulty-scaled values.</div>
<div class="bar"><input id="q" placeholder="Search definition or display name"><select id="cat"><option value="">All categories</option><option>Creature</option><option>Human</option><option>Orc</option><option>Other/Special</option></select><label><input id="tests" type="checkbox" style="min-width:auto"> Include test/debug</label><span class="count" id="count"></span></div>
<table><thead><tr><th>Definition</th><th>Category</th><th>Health</th><th>Max Health</th><th>Strength</th><th>Dexterity</th><th>Level</th><th>XP</th></tr></thead><tbody id="body"></tbody></table><div id="details" class="details hidden"></div>
<script id="data" type="application/json">` + safeJSON + `</script><script>
const data=JSON.parse(document.getElementById('data').textContent), body=document.getElementById('body'), details=document.getElementById('details');
const A={h:'AttributeSet_Health.Health',mh:'AttributeSet_Health.MaxHealth',s:'AttributeSet_Strength.Strength',d:'AttributeSet_Dexterity.Dexterity',l:'AttributeSet_LevelProgression.Level',xp:'AttributeSet_LevelProgression.XPKillOrDefeatBounty'};
function val(o,k){const v=o.Attributes[k];return v===undefined?'':v}function render(){const q=document.getElementById('q').value.toLowerCase(),cat=document.getElementById('cat').value,tests=document.getElementById('tests').checked;let rows=data.filter(x=>(tests||!x.Test)&&(!cat||x.Category===cat)&&(!q||x.Name.toLowerCase().includes(q)||x.Display.toLowerCase().includes(q)));document.getElementById('count').textContent=rows.length+' definitions';body.innerHTML='';for(const x of rows){const tr=document.createElement('tr');tr.innerHTML='<td class="name"></td><td></td><td class="num"></td><td class="num"></td><td class="num"></td><td class="num"></td><td class="num"></td><td class="num"></td>';tr.children[0].textContent=x.Name;tr.children[1].textContent=x.Category;[A.h,A.mh,A.s,A.d,A.l,A.xp].forEach((k,i)=>tr.children[i+2].textContent=val(x,k));tr.onclick=()=>{details.classList.remove('hidden');details.textContent=x.Name+'\n\n'+Object.entries(x.Attributes).sort().map(([k,v])=>k+' = '+v).join('\n');details.scrollIntoView({behavior:'smooth',block:'nearest'})};body.appendChild(tr)}}
['q','cat','tests'].forEach(id=>document.getElementById(id).addEventListener('input',render));render();
</script></body></html>`
	return os.WriteFile(filepath.Join(root, "G1R_CharacterDefinition_Explorer.html"), []byte(html), 0644)
}

func copyHarvesterIntoRelease(root string) error {
	dest := filepath.Join(root, "tools", "G1R_CharacterDefinitionHarvester")
	if err := os.MkdirAll(filepath.Join(dest, "Scripts"), 0755); err != nil {
		return err
	}
	for _, f := range []string{"main.lua", "DefinitionRegistry.lua"} {
		data, err := embeddedAssets.ReadFile("assets/harvester/" + f)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dest, "Scripts", f), data, 0644); err != nil {
			return err
		}
	}
	data, err := embeddedAssets.ReadFile("assets/harvester/enabled.txt")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, "enabled.txt"), data, 0644)
}

func writeSummaryAndReadme(root string, r *HarvestReport) error {
	coverage := attributeCoverage(r)
	categories := map[string]int{}
	tests := 0
	for _, n := range r.DefinitionOrder {
		categories[registryCategory(n)]++
		if isTestOrDebug(n) {
			tests++
		}
	}
	summary := fmt.Sprintf(`G1R CharacterDefinition Database Summary

Generated: %s
Toolkit version: %s
Harvester version: %s
Source: %s

Definitions parsed: %d
Base attribute records: %d
Unique base attributes: %d
Unresolved definitions: %d
Human: %d
Orc: %d
Creature: %d
Other/Special: %d
Test/debug heuristic flags: %d
Difficulty override records: %d
Tag override records: %d
Initial attribute records: %d
Warnings: %d
Parse errors: %d

IMPORTANT
The exported values are raw CharacterDefinition.m_InitialValues. They are not
necessarily final live values after difficulty or runtime initialization.
`, time.Now().Format(time.RFC3339), toolkitVersion, r.HeaderVersion, r.SourcePath, len(r.Definitions), r.RecordCounts["BASE"], len(coverage), maxInt(r.UnresolvedCount, len(r.Unresolved)), categories["Human"], categories["Orc"], categories["Creature"], categories["Other/Special"], tests, r.RecordCounts["DIFFICULTY"], r.RecordCounts["TAG"], r.RecordCounts["INITIAL_ATTRIBUTE"], len(r.Warnings), len(r.ParseErrors))
	if err := os.WriteFile(filepath.Join(root, "Summary.txt"), []byte(summary), 0644); err != nil {
		return err
	}

	var validation strings.Builder
	validation.WriteString("G1R CharacterDefinition Harvest Validation\n\n")
	if len(r.ParseErrors) == 0 {
		validation.WriteString("Parse errors: none\n")
	} else {
		validation.WriteString("Parse errors:\n")
		for _, x := range r.ParseErrors {
			validation.WriteString("- " + x + "\n")
		}
	}
	if len(r.Warnings) == 0 {
		validation.WriteString("Warnings: none\n")
	} else {
		validation.WriteString("Warnings:\n")
		for _, x := range r.Warnings {
			validation.WriteString("- " + x + "\n")
		}
	}
	if err := os.WriteFile(filepath.Join(root, "Validation.txt"), []byte(validation.String()), 0644); err != nil {
		return err
	}

	readme := `Gothic 1 Remake CharacterDefinition Database

This folder was generated locally by G1R CharacterDefinition Toolkit.
No ChatGPT or online service is required.

START HERE
- G1R_CharacterDefinition_Explorer.html: searchable browser
- G1R_CharacterDefinition_Database.xlsx: Excel workbook
- data/normalized: CSV files
- data/json: complete structured JSON
- data/lua: mod-friendly Lua lookup tables
- data/raw: untouched harvester TSV
- Validation.txt: completeness warnings/errors

IMPORTANT LIMITATION
Values are raw CharacterDefinition.m_InitialValues and may differ from final
live values after difficulty and other runtime processing.

REPRODUCING THE DATA
Install tools/G1R_CharacterDefinitionHarvester under ue4ss/Mods, launch the
game, load a save, wait for COMPLETE in UE4SS.log, then process the resulting
TSV with G1R CharacterDefinition Toolkit.
`
	return os.WriteFile(filepath.Join(root, "README_FIRST.txt"), []byte(readme), 0644)
}

func writeManifest(root string, r *HarvestReport) error {
	obj := map[string]any{"toolkit": toolkitName, "toolkit_version": toolkitVersion, "generated_at": time.Now().Format(time.RFC3339), "source_harvest": filepath.Base(r.SourcePath), "definitions": len(r.Definitions), "base_records": r.RecordCounts["BASE"], "unresolved": maxInt(r.UnresolvedCount, len(r.Unresolved)), "warnings": len(r.Warnings)}
	data, _ := json.MarshalIndent(obj, "", "  ")
	return os.WriteFile(filepath.Join(root, "MANIFEST.json"), append(data, '\n'), 0644)
}

func writeChecksums(root string) error {
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		if rel == "CHECKSUMS_SHA256.txt" {
			return nil
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	var b strings.Builder
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		b.WriteString(hex.EncodeToString(sum[:]) + "  " + filepath.ToSlash(rel) + "\n")
	}
	return os.WriteFile(filepath.Join(root, "CHECKSUMS_SHA256.txt"), []byte(b.String()), 0644)
}

func zipDirectory(root, zipPath string) error {
	out, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	err = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(filepath.Dir(root), path)
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(w, f)
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	closeErr := zw.Close()
	fileCloseErr := out.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return fileCloseErr
}

func printProcessResult(r ProcessResult) {
	fmt.Printf("\nDatabase created successfully.\nDefinitions: %d\nBase records: %d\nUnresolved: %d\nFolder: %s\nZIP: %s\n", r.Definitions, r.BaseRecords, r.Unresolved, r.OutputDir, r.ZipPath)
}

func printValidation(r *HarvestReport) {
	fmt.Printf("Harvest: %s\nDefinitions parsed: %d\nRegistry count: %d\nBase records: %d\nUnresolved: %d\nWarnings: %d\nParse errors: %d\n", r.SourcePath, len(r.Definitions), r.RegistryCount, r.RecordCounts["BASE"], maxInt(r.UnresolvedCount, len(r.Unresolved)), len(r.Warnings), len(r.ParseErrors))
	for _, x := range r.ParseErrors {
		fmt.Println("ERROR:", x)
	}
	for _, x := range r.Warnings {
		fmt.Println("WARNING:", x)
	}
	if len(r.ParseErrors) == 0 && len(r.Warnings) == 0 {
		fmt.Println("Validation result: CLEAN")
	}
}

func allAttributes(r *HarvestReport) []string {
	seen := map[string]bool{}
	for _, n := range r.DefinitionOrder {
		for a := range r.Definitions[n].Attributes {
			seen[a] = true
		}
	}
	preferred := combatAttributes()
	var result []string
	for _, a := range preferred {
		if seen[a] {
			result = append(result, a)
			delete(seen, a)
		}
	}
	var rest []string
	for a := range seen {
		rest = append(rest, a)
	}
	sort.Strings(rest)
	return append(result, rest...)
}

func combatAttributes() []string {
	return []string{
		"AttributeSet_Health.Health", "AttributeSet_Health.MaxHealth", "AttributeSet_Strength.Strength", "AttributeSet_Dexterity.Dexterity",
		"AttributeSet_LevelProgression.Level", "AttributeSet_LevelProgression.Experience", "AttributeSet_LevelProgression.SkillPoints",
		"AttributeSet_LevelProgression.XPKillOrDefeatBounty", "AttributeSet_LevelProgression.XPExecutedBounty",
		"AttributeSet_Armor.SuperArmor", "AttributeSet_Armor.MaxSuperArmor", "AttributeSet_Armor.Resistance_Blunt", "AttributeSet_Armor.Resistance_Edge", "AttributeSet_Armor.Resistance_Point", "AttributeSet_Armor.Resistance_Fire", "AttributeSet_Armor.Resistance_Energy", "AttributeSet_Armor.Resistance_Ice", "AttributeSet_Armor.Resistance_Wind",
		"AttributeSet_Mana.Mana", "AttributeSet_Mana.MaxMana", "AttributeSet_Movement.SpeedModifier", "AttributeSet_Pickpocketing.PickPocketing",
		"AttributeSet_Oxygen.Oxygen", "AttributeSet_Oxygen.MaxOxygen", "AttributeSet_Oxygen.OxygenDepletionRate", "AttributeSet_Oxygen.OxygenRecoveryRate", "AttributeSet_Oxygen.CriticalLevelPercent",
		"AttributeSet_Alcohol.Alcohol", "AttributeSet_Alcohol.MaxAlcohol", "AttributeSet_Alcohol.AlcoholDepletionRate", "AttributeSet_Swampweed.Swampweed", "AttributeSet_Swampweed.MaxSwampweed", "AttributeSet_Swampweed.SwampweedDepletionRate",
	}
}

func attributeCoverage(r *HarvestReport) map[string]int {
	m := map[string]int{}
	for _, n := range r.DefinitionOrder {
		for a := range r.Definitions[n].Attributes {
			m[a]++
		}
	}
	return m
}
func registryCategory(name string) string {
	switch {
	case strings.HasPrefix(name, "CharacterDefinition_Human"):
		return "Human"
	case strings.HasPrefix(name, "CharacterDefinition_Orc"):
		return "Orc"
	case strings.HasPrefix(name, "CharacterDefinition_Creature"):
		return "Creature"
	default:
		return "Other/Special"
	}
}
func isTestOrDebug(name string) bool {
	s := strings.ToLower(name)
	return strings.Contains(s, "test") || strings.Contains(s, "dummy") || strings.Contains(s, "debug")
}
func isBaseDefinition(name string) bool {
	return name == "CharacterDefinition_Creature" || name == "CharacterDefinition_Human" || name == "CharacterDefinition_Orc"
}
func displayName(name string) string { return strings.TrimPrefix(name, "CharacterDefinition_") }
func boolText(b bool) string {
	if b {
		return "True"
	}
	return "False"
}
func boolPtrText(b *bool) string {
	if b == nil {
		return ""
	}
	return boolText(*b)
}
func ptrValue(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}
func initialClasses(a []InitialAttribute) []string {
	r := make([]string, 0, len(a))
	for _, x := range a {
		r = append(r, x.Class)
	}
	return r
}
func joinInitialClasses(a []InitialAttribute) string { return strings.Join(initialClasses(a), " | ") }
func scalarString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}
func shortAttributeName(attr string) string {
	if i := strings.LastIndex(attr, "."); i >= 0 {
		return attr[i+1:]
	}
	return attr
}
func luaQuote(s string) string { return strconv.Quote(s) }
func luaValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case string:
		return luaQuote(x)
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return luaQuote(fmt.Sprint(x))
	}
}
func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
