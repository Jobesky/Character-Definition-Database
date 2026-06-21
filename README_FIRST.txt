G1R CHARACTERDEFINITION TOOLKIT v1.0.0
=====================================

PURPOSE
-------
This is a local, self-contained Windows tool for reproducing the Gothic 1
Remake CharacterDefinition harvest and turning the raw TSV into a usable
community database. It does not require ChatGPT, Python, Excel, or an online
service.

The toolkit can:

1. Install/update the read-only UE4SS CharacterDefinition harvester.
2. Build a new DefinitionRegistry.lua from UE4SS_ObjectDump.txt.
3. Validate G1R_CharacterDefinition_Harvest.tsv.
4. Convert the TSV into CSV, JSON, Lua, HTML, and XLSX outputs.
5. Create a complete release folder, SHA-256 checksums, and a ZIP archive.

REQUIREMENTS
------------
- Windows 10/11, 64-bit
- Gothic 1 Remake
- UE4SS already installed and working

The toolkit does NOT install UE4SS.

QUICK START: NORMAL HARVEST
---------------------------
1. Extract this entire ZIP somewhere outside the game folder.
2. Run Launch_Toolkit.bat.
3. Choose:
       1. Install or update the UE4SS harvester
4. Select the detected Gothic installation, or paste one of these paths:
       Gothic 1 Remake game folder
       G1R\Binaries\Win64 folder
       ue4ss folder
       ue4ss\Mods folder
5. Launch Gothic 1 Remake and load any save.
6. Wait until either:
       UE4SS.log reports the harvester is COMPLETE
   or:
       G1R_CharacterDefinition_Harvest_STATUS.txt says COMPLETE
7. Close Gothic. Saving is not required.
8. The raw file will be here:
       ...\ue4ss\Mods\G1R_CharacterDefinitionHarvester\
       G1R_CharacterDefinition_Harvest.tsv
9. Run the toolkit again and choose:
       3. Process a harvested TSV into a complete database
10. Select the TSV. The toolkit creates a release folder and ZIP beside it,
    unless you choose another output folder.

AFTER A GAME UPDATE: REFRESH THE REGISTRY
-----------------------------------------
The included registry contains the 1,095 definitions found in the current
object dump. To detect additions or removals after a patch:

1. Generate a fresh UE4SS_ObjectDump.txt using UE4SS.
2. Run the toolkit.
3. Choose:
       2. Build a fresh registry from UE4SS_ObjectDump.txt
4. Select the object dump.
5. Let the toolkit install the generated DefinitionRegistry.lua.
6. Run the normal harvest again.

DATABASE OUTPUTS
----------------
The processor creates:

- Searchable HTML explorer
- Filterable XLSX workbook
- One-row-per-definition CSV
- Long-form one-row-per-attribute CSV
- Attribute coverage CSV
- Difficulty/tag override CSVs
- Initial AttributeSet class CSV
- Complete JSON export
- Complete Lua lookup table
- Combat-focused Lua lookup table
- Raw TSV copy
- Validation report
- Summary and manifest
- SHA-256 checksums
- Archived ZIP

DRAG-AND-DROP
-------------
You may drag either of these directly onto the EXE:

- G1R_CharacterDefinition_Harvest.tsv
    -> builds the complete database

- UE4SS_ObjectDump.txt
    -> builds a fresh DefinitionRegistry.lua

COMMAND LINE
------------
  G1R_CharacterDefinitionToolkit.exe install [game-or-Mods-path] [registry]
  G1R_CharacterDefinitionToolkit.exe registry <objectdump> [output-folder]
  G1R_CharacterDefinitionToolkit.exe process <harvest.tsv> [output-folder]
  G1R_CharacterDefinitionToolkit.exe verify <harvest.tsv>

SAFETY
------
The included UE4SS harvester is read-only by design. It reads
CharacterDefinition default objects and exports their reflected fields. It
does not intentionally write live actors, Health, Strength, Dexterity, or save
data. A source copy is included for inspection.

IMPORTANT DATA LIMITATION
-------------------------
The output contains raw CharacterDefinition.m_InitialValues. These values are
not guaranteed to equal final live gameplay values after difficulty scaling or
other runtime initialization.

WINDOWS WARNING
---------------
The EXE is an unsigned community-built program, so Windows SmartScreen or
antivirus software may warn about an unknown publisher. The complete Go source
is included under Source and uses only the Go standard library. Advanced users
can rebuild it with:

  go build -o G1R_CharacterDefinitionToolkit.exe .

MANUAL INSTALLATION
-------------------
The Manual_Harvester folder contains the same UE4SS mod in ordinary files. Copy
G1R_CharacterDefinitionHarvester into ue4ss\Mods if you prefer not to use the
installer function.
