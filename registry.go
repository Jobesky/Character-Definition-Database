-- G1R CharacterDefinition Harvester (automatic, read-only)
--
-- Reads every CharacterDefinition CDO named in DefinitionRegistry.lua and exports:
--   * m_InitialValues
--   * m_InitialValuesForDifficulties
--   * m_InitialValuesForTags
--   * m_InitialAttributes
--   * species / character type / size / selected direct metadata
--
-- This script performs no UObject writes and does not touch save data.

local MOD_NAME = "G1R_CharacterDefinitionHarvester"
local VERSION = "1.1.0-toolkit-read-only"
local BATCH_SIZE = 8
local BATCH_INTERVAL_MS = 150
local READY_CHECK_MS = 3000
local MAX_READY_CHECKS = 60
local MAX_PASSES = 3
local RETRY_DELAY_MS = 5000

local function log(message)
    print("[G1R_DefinitionHarvester " .. VERSION .. "] " .. tostring(message) .. "\n")
end

local function safe(fn, fallback)
    local ok, value = pcall(fn)
    if ok then return value end
    return fallback
end

local function scriptDir()
    local info = safe(function() return debug.getinfo(1, "S") end, nil)
    if not info or not info.source then return nil end
    local source = tostring(info.source)
    if source:sub(1, 1) == "@" then source = source:sub(2) end
    return source:match("^(.*[\\/])[^\\/]*$")
end

local DIR = scriptDir()
if DIR then
    package.path = package.path .. ";" .. DIR .. "?.lua"
end

local Definitions = require("DefinitionRegistry")
local OUTPUT_PATH = (DIR and (DIR .. "..\\G1R_CharacterDefinition_Harvest.tsv"))
    or "G1R_CharacterDefinition_Harvest.tsv"
local STATUS_PATH = (DIR and (DIR .. "..\\G1R_CharacterDefinition_Harvest_STATUS.txt"))
    or "G1R_CharacterDefinition_Harvest_STATUS.txt"

local function cleanText(value)
    local text = tostring(value == nil and "" or value)
    text = text:gsub("\r", " "):gsub("\n", " "):gsub("\t", " ")
    return text
end

local function valueText(value)
    if value == nil then return "nil" end

    local unwrapped = safe(function()
        if value.get ~= nil then return value:get() end
        return value
    end, value)
    if unwrapped ~= nil then value = unwrapped end

    if value == nil then return "nil" end
    if type(value) == "number" or type(value) == "boolean" or type(value) == "string" then
        return tostring(value)
    end

    local text = safe(function() return value:ToString() end, nil)
    if text ~= nil then return tostring(text) end

    text = safe(function() return value:GetFullName() end, nil)
    if text ~= nil then return tostring(text) end

    return tostring(value)
end

local function readNumber(value)
    local candidates = {
        function() return value:get() end,
        function() return value:get().Value end,
        function() return value.Value end,
        function() return value:get().CurrentValue end,
        function() return value.CurrentValue end,
        function() return value:get().BaseValue end,
        function() return value.BaseValue end,
    }
    for _, fn in ipairs(candidates) do
        local current = safe(fn, nil)
        if type(current) == "number" then return current end
    end
    return nil
end

local function unwrap(value)
    if value == nil then return nil end
    return safe(function()
        if value.get ~= nil then return value:get() end
        return value
    end, value)
end

local function getField(value, field)
    if value == nil then return nil end
    local direct = safe(function() return value[field] end, nil)
    if direct ~= nil then return direct end
    local unwrapped = unwrap(value)
    if unwrapped ~= nil and unwrapped ~= value then
        return safe(function() return unwrapped[field] end, nil)
    end
    return nil
end

local function eachMap(map, callback)
    if map == nil then return false, 0 end
    map = unwrap(map) or map
    local forEach = safe(function() return map.ForEach end, nil)
    if forEach == nil then return false, 0 end

    local count = 0
    local ok = pcall(function()
        map:ForEach(function(key, value)
            count = count + 1
            callback(key, value, count)
        end)
    end)
    return ok, count
end

local function eachArray(array, callback)
    if array == nil then return false, 0 end
    array = unwrap(array) or array
    local forEach = safe(function() return array.ForEach end, nil)
    if forEach == nil then return false, 0 end

    local count = 0
    local ok = pcall(function()
        array:ForEach(function(index, value)
            count = count + 1
            callback(index, value, count)
        end)
    end)
    return ok, count
end


local function writeStatus(text)
    local file = io.open(STATUS_PATH, "w")
    if not file then return false end
    file:write(tostring(text), "\n")
    file:flush()
    file:close()
    return true
end

local function appendLines(lines)
    local file, err = io.open(OUTPUT_PATH, "a")
    if not file then
        log("ERROR opening output file: " .. tostring(err))
        return false
    end
    for _, line in ipairs(lines) do
        file:write(line, "\n")
    end
    file:flush()
    file:close()
    return true
end

local function resetOutput()
    local file, err = io.open(OUTPUT_PATH, "w")
    if not file then
        log("ERROR creating output file: " .. tostring(err))
        return false
    end
    file:write("# G1R CharacterDefinition harvest\n")
    file:write("# version\t", VERSION, "\n")
    file:write("# registry_count\t", tostring(#Definitions), "\n")
    file:write("# columns vary by record type; tab-separated\n")
    file:write("# DEF name full_name species character_type size_group can_attack persistent\n")
    file:write("# BASE name attribute value\n")
    file:write("# DIFFICULTY name difficulty attribute value\n")
    file:write("# TAG name tag attribute value\n")
    file:write("# INITIAL_ATTRIBUTE name index object\n")
    file:write("# UNRESOLVED name\n")
    file:flush()
    file:close()
    writeStatus("RUNNING\nDefinitions requested: " .. tostring(#Definitions) .. "\nOutput: " .. OUTPUT_PATH)
    return true
end

local function findDefinitionCdo(className)
    return StaticFindObject("/Script/Angelscript.Default__" .. className)
end

local function scalarOrText(value)
    local number = readNumber(value)
    if number ~= nil then return tostring(number) end
    return valueText(value)
end

local function dumpSimpleMap(lines, recordType, definitionName, map)
    local ok, count = eachMap(map, function(key, value)
        lines[#lines + 1] = table.concat({
            recordType,
            cleanText(definitionName),
            cleanText(valueText(key)),
            cleanText(scalarOrText(value)),
        }, "\t")
    end)
    return ok, count
end

local function nestedInitialValues(value)
    local map = getField(value, "m_InitialValues")
    if map ~= nil then return map end
    local unwrapped = unwrap(value)
    if unwrapped ~= nil then
        return getField(unwrapped, "m_InitialValues")
    end
    return nil
end

local function dumpNestedMap(lines, recordType, definitionName, outerMap)
    local outerOk, outerCount = eachMap(outerMap, function(outerKey, outerValue)
        local outerName = cleanText(valueText(outerKey))
        local innerMap = nestedInitialValues(outerValue)
        if innerMap == nil then
            lines[#lines + 1] = table.concat({
                recordType .. "_UNREADABLE",
                cleanText(definitionName),
                outerName,
                cleanText(valueText(outerValue)),
            }, "\t")
            return
        end

        local innerOk, innerCount = eachMap(innerMap, function(key, value)
            lines[#lines + 1] = table.concat({
                recordType,
                cleanText(definitionName),
                outerName,
                cleanText(valueText(key)),
                cleanText(scalarOrText(value)),
            }, "\t")
        end)

        if not innerOk or innerCount == 0 then
            lines[#lines + 1] = table.concat({
                recordType .. "_EMPTY",
                cleanText(definitionName),
                outerName,
            }, "\t")
        end
    end)
    return outerOk, outerCount
end

local function dumpDefinition(name)
    local definition = findDefinitionCdo(name)
    if definition == nil then return false, { "UNRESOLVED\t" .. cleanText(name) } end

    local lines = {}
    local fullName = safe(function() return definition:GetFullName() end, "")
    local species = getField(definition, "m_Species")
    local characterType = getField(definition, "m_CharacterType")
    local sizeGroup = getField(definition, "m_CharacterSizeGroup")
    local canAttack = getField(definition, "m_CanAttack")
    local persistent = getField(definition, "bPersistent")

    lines[#lines + 1] = table.concat({
        "DEF",
        cleanText(name),
        cleanText(fullName),
        cleanText(valueText(species)),
        cleanText(valueText(characterType)),
        cleanText(valueText(sizeGroup)),
        cleanText(valueText(canAttack)),
        cleanText(valueText(persistent)),
    }, "\t")

    local baseMap = getField(definition, "m_InitialValues")
    local baseOk, baseCount = dumpSimpleMap(lines, "BASE", name, baseMap)
    if not baseOk then
        lines[#lines + 1] = "BASE_UNREADABLE\t" .. cleanText(name)
    elseif baseCount == 0 then
        lines[#lines + 1] = "BASE_EMPTY\t" .. cleanText(name)
    end

    local difficultyMap = getField(definition, "m_InitialValuesForDifficulties")
    local diffOk, diffCount = dumpNestedMap(lines, "DIFFICULTY", name, difficultyMap)
    if difficultyMap ~= nil and not diffOk then
        lines[#lines + 1] = "DIFFICULTY_UNREADABLE\t" .. cleanText(name)
    elseif difficultyMap ~= nil and diffCount == 0 then
        lines[#lines + 1] = "DIFFICULTY_EMPTY\t" .. cleanText(name)
    end

    local tagMap = getField(definition, "m_InitialValuesForTags")
    local tagOk, tagCount = dumpNestedMap(lines, "TAG", name, tagMap)
    if tagMap ~= nil and not tagOk then
        lines[#lines + 1] = "TAG_UNREADABLE\t" .. cleanText(name)
    elseif tagMap ~= nil and tagCount == 0 then
        lines[#lines + 1] = "TAG_EMPTY\t" .. cleanText(name)
    end

    local attributes = getField(definition, "m_InitialAttributes")
    local attrOk, attrCount = eachArray(attributes, function(index, value, ordinal)
        lines[#lines + 1] = table.concat({
            "INITIAL_ATTRIBUTE",
            cleanText(name),
            cleanText(index ~= nil and valueText(index) or ordinal),
            cleanText(valueText(value)),
        }, "\t")
    end)
    if attributes ~= nil and not attrOk then
        lines[#lines + 1] = "INITIAL_ATTRIBUTE_UNREADABLE\t" .. cleanText(name)
    elseif attributes ~= nil and attrCount == 0 then
        lines[#lines + 1] = "INITIAL_ATTRIBUTE_EMPTY\t" .. cleanText(name)
    end

    lines[#lines + 1] = "END\t" .. cleanText(name)
    return true, lines
end

local state = {
    started = false,
    done = false,
    busy = false,
    readyChecks = 0,
    pass = 1,
    list = Definitions,
    index = 1,
    found = 0,
    foundNames = {},
    unresolved = {},
    permanentUnresolved = {},
    recordsWritten = 0,
    waitingRetry = false,
}

local function witnessReady()
    return findDefinitionCdo("CharacterDefinition_Creature_Molerat") ~= nil
        or findDefinitionCdo("CharacterDefinition_Human_AITestDummy") ~= nil
end

local function finishHarvest()
    state.done = true
    local summary = {
        "# SUMMARY",
        "# definitions_requested\t" .. tostring(#Definitions),
        "# definitions_found\t" .. tostring(state.found),
        "# definitions_unresolved\t" .. tostring(#state.permanentUnresolved),
        "# passes_completed\t" .. tostring(state.pass),
        "# records_written\t" .. tostring(state.recordsWritten),
    }
    appendLines(summary)
    writeStatus("COMPLETE\nDefinitions requested: " .. tostring(#Definitions)
        .. "\nDefinitions found: " .. tostring(state.found)
        .. "\nDefinitions unresolved: " .. tostring(#state.permanentUnresolved)
        .. "\nOutput: " .. OUTPUT_PATH)
    log("COMPLETE. requested=" .. tostring(#Definitions)
        .. " found=" .. tostring(state.found)
        .. " unresolved=" .. tostring(#state.permanentUnresolved)
        .. " output=" .. OUTPUT_PATH)
end

local function beginNextPassOrFinish()
    if #state.unresolved > 0 and state.pass < MAX_PASSES then
        local nextList = state.unresolved
        state.unresolved = {}
        state.pass = state.pass + 1
        state.list = nextList
        state.index = 1
        log("Pass " .. tostring(state.pass - 1) .. " complete; retrying "
            .. tostring(#nextList) .. " unresolved definitions after delay.")
        state.waitingRetry = true
        ExecuteWithDelay(RETRY_DELAY_MS, function()
            state.waitingRetry = false
        end)
        return
    end

    state.permanentUnresolved = state.unresolved
    finishHarvest()
end

local function processBatch()
    if state.done or state.busy or state.waitingRetry or not state.started then return end
    state.busy = true

    ExecuteInGameThread(function()
        local lines = {}
        local processed = 0

        while processed < BATCH_SIZE and state.index <= #state.list do
            local name = state.list[state.index]
            state.index = state.index + 1
            processed = processed + 1

            local ok, defLines = dumpDefinition(name)
            if ok then
                if not state.foundNames[name] then
                    state.foundNames[name] = true
                    state.found = state.found + 1
                end
            else
                state.unresolved[#state.unresolved + 1] = name
            end

            for _, line in ipairs(defLines) do
                lines[#lines + 1] = line
            end
        end

        if #lines > 0 then
            appendLines(lines)
            state.recordsWritten = state.recordsWritten + #lines
        end

        if state.index > #state.list then
            beginNextPassOrFinish()
        end

        state.busy = false
    end)
end

log("Loaded. Read-only automatic harvester; no console command is required.")
log("Registry contains " .. tostring(#Definitions) .. " CharacterDefinitions.")
log("Output will be written to: " .. OUTPUT_PATH)

LoopAsync(READY_CHECK_MS, function()
    if state.done then return true end
    if state.started then return true end

    state.readyChecks = state.readyChecks + 1
    local ready = safe(witnessReady, false)
    if ready then
        if not resetOutput() then
            state.done = true
            return true
        end
        state.started = true
        log("CharacterDefinition CDOs are ready. Automatic harvest started.")
        return true
    end

    if state.readyChecks >= MAX_READY_CHECKS then
        log("FAILED: CharacterDefinition CDOs never became available within the wait period.")
        writeStatus("FAILED: CharacterDefinition CDOs never became available within the wait period.")
        state.done = true
        return true
    end

    if state.readyChecks == 1 or state.readyChecks % 10 == 0 then
        log("Waiting for CharacterDefinition CDOs... check " .. tostring(state.readyChecks)
            .. "/" .. tostring(MAX_READY_CHECKS))
    end
    return false
end)

LoopAsync(BATCH_INTERVAL_MS, function()
    if state.done then return true end
    processBatch()
    return false
end)
