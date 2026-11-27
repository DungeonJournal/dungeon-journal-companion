-- Dungeon Journal Companion: a small addon the Dungeon Journal Companion app
-- installs for the players who use the app (it isn't part of Dungeon Journal
-- itself). Inside dungeons and raids it notes what the app sends to
-- foreverjournal.pro, so the journal's loot, boss levels and quests can be
-- checked against what players really see:
--   * loot: every corpse or object opened, its items (with their name and
--     rarity as the loot window shows them) and amounts, and the mob's name
--   * kill: every death Dungeon Journal's run log counts (its RunLog.lua
--     calls FDJ.CollectKill when this addon is there), so a drop chance has
--     its number of kills
--   * unit: each creature's name, level and rank as the client shows it
--   * quests: a quest offered, accepted, progressed or handed in that
--     belongs to a dungeon or raid (the journal knows it, or it happened
--     inside an instance): giver, turn-in, place, objectives, rewards
-- No character names or realms. Each record is one JSON line in
-- ForeverDungeonJournalCollect.records, numbered (s) so the app sends each
-- once. The game writes the file on logout, /reload or a disconnect.
local FDJ = _G.ForeverDungeonJournal_NS
if not FDJ then return end

local FORMAT = 1
local MAX_RECORDS = 4000
local MAX_PENDING = 120

-- ------------------------------------------------------------ helpers
local function Plain(v)
    if type(issecretvalue) == "function" and issecretvalue(v) then return nil end
    return v
end

-- true when the game hides the value from addons (a "secret" value)
local function Hidden(v)
    return type(issecretvalue) == "function" and issecretvalue(v) and true or false
end

local function Now() return (GetServerTime and GetServerTime()) or time() end

local function Store()
    local db = _G.ForeverDungeonJournalCollect
    if type(db) ~= "table" then
        db = {}
        _G.ForeverDungeonJournalCollect = db
    end
    db.v = FORMAT
    db.seq = tonumber(db.seq) or 0
    if type(db.records) ~= "table" then db.records = {} end
    if type(db.pending) ~= "table" then db.pending = {} end
    return db
end

-- Why something couldn't be read (WoW Forever hides some values inside
-- instances). Kept in the saved file only, never sent: counts per reason and
-- the first error text, so problems can be found and fixed.
local function Diag(key, detail)
    local db = Store()
    if type(db.diag) ~= "table" then db.diag = {} end
    db.diag[key] = (tonumber(db.diag[key]) or 0) + 1
    if detail ~= nil and db.diag[key .. " (first)"] == nil then
        db.diag[key .. " (first)"] = tostring(detail):sub(1, 200)
    end
end

-- JSON, enough for these records: strings, numbers, booleans, lists, maps.
local Encode
local function EncodeString(s)
    s = s:gsub('[%c"\\]', function(c)
        if c == '"' then return '\\"' end
        if c == "\\" then return "\\\\" end
        if c == "\n" then return "\\n" end
        if c == "\t" then return "\\t" end
        return string.format("\\u%04x", c:byte())
    end)
    return '"' .. s .. '"'
end

local function EncodeNumber(n)
    if n ~= n or n == math.huge or n == -math.huge then return "null" end
    if n == math.floor(n) and math.abs(n) < 2 ^ 53 then return string.format("%d", n) end
    local s = string.format("%.4f", n):gsub("0+$", ""):gsub("%.$", "")
    return s
end

Encode = function(v)
    local t = type(v)
    if t == "string" then return EncodeString(v) end
    if t == "number" then return EncodeNumber(v) end
    if t == "boolean" then return v and "true" or "false" end
    if t ~= "table" then return "null" end
    local n = #v
    if n > 0 or next(v) == nil then
        local out = {}
        for i = 1, n do out[i] = Encode(v[i]) end
        return "[" .. table.concat(out, ",") .. "]"
    end
    local keys = {}
    for k in pairs(v) do if type(k) == "string" then keys[#keys + 1] = k end end
    table.sort(keys)
    local out = {}
    for _, k in ipairs(keys) do out[#out + 1] = EncodeString(k) .. ":" .. Encode(v[k]) end
    return "{" .. table.concat(out, ",") .. "}"
end
FDJ.CollectEncode = Encode

local build
local function Build()
    if build == nil then
        local _, b = GetBuildInfo()
        build = tonumber(Plain(b)) or 0
    end
    return build
end

local function PlayerLevel()
    local ok, level = pcall(UnitLevel, "player")
    return ok and tonumber(Plain(level)) or nil
end

-- Inside a dungeon or raid: its map ID (GetInstanceInfo's 8th) and difficulty.
local function Instance()
    if not IsInInstance then return nil end
    local ok, inside, kind = pcall(IsInInstance)
    if not ok or not Plain(inside) or (kind ~= "party" and kind ~= "raid") then return nil end
    local _, _, difficulty, _, _, _, _, map = GetInstanceInfo()
    return tonumber(Plain(map)), tonumber(Plain(difficulty)), kind
end

local function Add(record)
    local db = Store()
    db.seq = db.seq + 1
    record.s = db.seq
    record.t = Now()
    record.b = Build()
    record.loc = GetLocale and GetLocale() or nil
    record.pl = record.pl or PlayerLevel()
    local ok, line = pcall(Encode, record)
    if not ok then return end
    local list = db.records
    list[#list + 1] = line
    if #list > MAX_RECORDS + 200 then
        local keep = {}
        for i = #list - MAX_RECORDS + 1, #list do keep[#keep + 1] = list[i] end
        db.records = keep
    end
end

-- Creature-0-server-map-zoneUID-npcID-spawnUID (GameObject-... likewise).
local function ParseGUID(guid)
    guid = Plain(guid)
    if type(guid) ~= "string" then return nil end
    local kind, _, _, _, _, id = strsplit("-", guid)
    id = tonumber(id)
    if not id then return nil end
    if kind == "Creature" or kind == "Vehicle" then return id, "npc", guid end
    if kind == "GameObject" then return id, "object", guid end
    return nil
end

local function ItemOf(link)
    link = Plain(link)
    return type(link) == "string" and tonumber(link:match("item:(%d+)")) or nil
end

local function Position()
    if not (C_Map and C_Map.GetBestMapForUnit and C_Map.GetPlayerMapPosition) then return nil end
    local ok, map = pcall(C_Map.GetBestMapForUnit, "player")
    map = ok and tonumber(Plain(map)) or nil
    if not map then return nil end
    local ok2, pos = pcall(C_Map.GetPlayerMapPosition, map, "player")
    if not ok2 or not pos or not pos.GetXY then return { map } end
    local x, y = pos:GetXY()
    x, y = tonumber(Plain(x)), tonumber(Plain(y))
    if not x or not y or (x == 0 and y == 0) then return { map } end
    return { map, math.floor(x * 1000 + 0.5) / 10, math.floor(y * 1000 + 0.5) / 10 }
end

-- ------------------------------------------------------------ names
-- Creature names seen this session (nameplates, target, mouseover), by GUID,
-- so a looted corpse can carry its mob's name.
local guidNames, guidNameCount = {}, 0

local function RememberName(guid, name)
    if type(guid) ~= "string" or type(name) ~= "string" or name == "" then return end
    if not guidNames[guid] then
        guidNameCount = guidNameCount + 1
        if guidNameCount > 1000 then guidNames, guidNameCount = {}, 1 end
    end
    guidNames[guid] = name
end

local function NameOf(guid)
    if guidNames[guid] then return guidNames[guid] end
    for _, unit in ipairs({ "target", "mouseover", "focus" }) do
        local ok, g = pcall(UnitGUID, unit)
        if ok and Plain(g) == guid then
            local ok2, n = pcall(UnitName, unit)
            n = ok2 and Plain(n) or nil
            if type(n) == "string" and n ~= "" then return n end
        end
    end
    return nil
end

-- ------------------------------------------------------------ loot
local looted = {} -- corpse GUIDs already written this session

local function OnLoot()
    local map, difficulty = Instance()
    if not map then return end
    if not (GetNumLootItems and GetLootSourceInfo) then return end
    local bySource, order = {}, {}
    for slot = 1, GetNumLootItems() do
        local link = GetLootSlotLink and GetLootSlotLink(slot)
        local item = ItemOf(link)
        local _, lootName, quantity, _, lootQuality = GetLootSlotInfo(slot)
        local itemName, quality = Plain(lootName), tonumber(Plain(lootQuality))
        local isMoney = GetLootSlotType and LOOT_SLOT_MONEY and GetLootSlotType(slot) == LOOT_SLOT_MONEY
        local sources = { pcall(GetLootSourceInfo, slot) }
        if sources[1] then
            for i = 2, #sources, 2 do
                local guid, count = Plain(sources[i]), tonumber(Plain(sources[i + 1]))
                local id, kind = ParseGUID(guid)
                if id and not looted[guid] then
                    local entry = bySource[guid]
                    if not entry then
                        entry = { k = "loot", g = guid, n = id, o = kind == "object" and 1 or nil, m = map, d = difficulty, i = {} }
                        if kind == "npc" then
                            entry.nm = NameOf(guid)
                            if not entry.nm then Diag("loot: mob name unknown") end
                        end
                        bySource[guid] = entry
                        order[#order + 1] = guid
                    end
                    if item then
                        -- { item ID, count, rarity (-1 unknown), name (if shown) }
                        local row = { item, count or tonumber(Plain(quantity)) or 1, quality or -1 }
                        if type(itemName) == "string" and itemName ~= "" then row[4] = itemName end
                        entry.i[#entry.i + 1] = row
                    elseif isMoney then
                        entry.money = 1
                    end
                end
            end
        end
    end
    for _, guid in ipairs(order) do
        looted[guid] = true
        Add(bySource[guid])
    end
end

-- ------------------------------------------------------------ kills
-- Systems/RunLog.lua: a death it counts, with the corpse's GUID.
function FDJ.CollectKill(guid, name, boss)
    local map, difficulty = Instance()
    if not map then return end
    local id, kind
    id, kind, guid = ParseGUID(guid)
    if not id or kind ~= "npc" then return end
    Add({ k = "kill", g = guid, n = id, m = map, d = difficulty, boss = boss and 1 or nil })
end

-- ------------------------------------------------------------ units
local seenUnit = {} -- npc:level this session

local function ObserveUnit(unit)
    local map, difficulty = Instance()
    if not map then return end
    local exists = UnitExists(unit)
    if Hidden(exists) then Diag("unit: exists hidden") return end
    if not exists or Plain(UnitIsPlayer(unit)) then return end
    local rawGuid = UnitGUID(unit)
    if Hidden(rawGuid) then Diag("unit: GUID hidden") return end
    local id, kind, guid = ParseGUID(rawGuid)
    if not id or kind ~= "npc" then return end
    local rawName = UnitName(unit)
    local name = Plain(rawName)
    if type(name) == "string" then RememberName(guid, name) elseif Hidden(rawName) then Diag("unit: name hidden") end
    local rawLevel = UnitLevel(unit)
    local level = tonumber(Plain(rawLevel))
    if not level then
        Diag(Hidden(rawLevel) and "unit: level hidden" or "unit: no level")
        return
    end
    local key = id .. ":" .. level
    if seenUnit[key] then return end
    seenUnit[key] = true
    local rank = UnitClassification and Plain(UnitClassification(unit)) or nil
    local hostile = UnitCanAttack and Plain(UnitCanAttack("player", unit)) and 1 or nil
    Add({ k = "unit", n = id, nm = type(name) == "string" and name or nil, lv = level, r = rank, m = map, d = difficulty, h = hostile })
end

-- ------------------------------------------------------------ quests
local known -- quest IDs the journal lists for a dungeon (its chains too)
local function Known(q)
    if not known then
        known = {}
        for _, dungeon in pairs(FDJ.DB or {}) do
            for _, quest in ipairs(type(dungeon) == "table" and dungeon.quests or {}) do
                if tonumber(quest.id) then known[tonumber(quest.id)] = true end
            end
        end
        for final, steps in pairs(FDJ.QUEST_PREREQ_CHAINS or {}) do
            if known[final] then
                for _, step in ipairs(steps) do
                    if tonumber(step.id) then known[tonumber(step.id)] = true end
                end
            end
        end
    end
    return known[q] == true
end

local flagged = {} -- quests that moved on inside an instance this session

local function Relevant(q)
    return Known(q) or flagged[q] or Instance() ~= nil
end

local function Rewards(kind, count)
    local out = {}
    for i = 1, count or 0 do
        local link = GetQuestItemLink and GetQuestItemLink(kind, i)
        local _, _, amount = GetQuestItemInfo(kind, i)
        local item = ItemOf(link)
        if item then out[#out + 1] = { item, tonumber(Plain(amount)) or 1 } end
    end
    return #out > 0 and out or nil
end

local function Giver()
    local id, kind = ParseGUID(UnitGUID and UnitGUID("npc"))
    return id, kind
end

local function QuestScreen(record)
    record.ti = Plain(GetTitleText and GetTitleText()) or nil
    record.r = Rewards("reward", GetNumQuestRewards and GetNumQuestRewards())
    record.ch = Rewards("choice", GetNumQuestChoices and GetNumQuestChoices())
    record.xp = GetRewardXP and tonumber(Plain(GetRewardXP())) or nil
    record.mo = GetRewardMoney and tonumber(Plain(GetRewardMoney())) or nil
    record.p = Position()
    record.m = Instance()
    return record
end

local offers = {} -- questID -> the "offer" record, until accepted

local function OnQuestDetail(startItem)
    local q = GetQuestID and tonumber(Plain(GetQuestID()))
    if not q or q == 0 then return end
    local id, kind = Giver()
    local record = QuestScreen({ k = "qd", q = q, gn = id, go = kind == "object" and 1 or nil, si = tonumber(Plain(startItem)) })
    record.ob = Plain(GetObjectiveText and GetObjectiveText()) or nil
    offers[q] = record
end

-- The quest log through C_QuestLog (WoW Forever has no GetQuestLogTitle),
-- with the old functions as a fallback for other clients.
local function NumLogEntries()
    if C_QuestLog and type(C_QuestLog.GetNumQuestLogEntries) == "function" then
        local ok, n = pcall(C_QuestLog.GetNumQuestLogEntries)
        if ok and tonumber(Plain(n)) then return tonumber(Plain(n)) end
    end
    if type(GetNumQuestLogEntries) == "function" then
        return tonumber(Plain(GetNumQuestLogEntries())) or 0
    end
    return 0
end

-- title, level, suggested group size, is it a header, quest ID
local function LogEntry(index)
    if C_QuestLog and type(C_QuestLog.GetInfo) == "function" then
        local ok, info = pcall(C_QuestLog.GetInfo, index)
        if ok and type(info) == "table" then
            return Plain(info.title), tonumber(Plain(info.level)), tonumber(Plain(info.suggestedGroup)),
                Plain(info.isHeader) and true or false, tonumber(Plain(info.questID))
        end
    end
    if type(GetQuestLogTitle) == "function" then
        local title, level, group, isHeader, _, _, _, id = GetQuestLogTitle(index)
        return Plain(title), tonumber(Plain(level)), tonumber(Plain(group)), Plain(isHeader) and true or false, tonumber(Plain(id))
    end
end

local function LogIndex(q)
    if C_QuestLog and C_QuestLog.GetLogIndexForQuestID then
        local ok, index = pcall(C_QuestLog.GetLogIndexForQuestID, q)
        if ok and tonumber(Plain(index)) then return tonumber(Plain(index)) end
    end
    for i = 1, NumLogEntries() do
        local _, _, _, isHeader, id = LogEntry(i)
        if not isHeader and id == q then return i end
    end
end

-- Keeps a quest's details until it proves to belong to a dungeon.
local function Hold(q, line)
    local pending = Store().pending
    pending[q] = line
    local count = 0
    for _ in pairs(pending) do count = count + 1 end
    if count > MAX_PENDING then
        for k in pairs(pending) do
            if k ~= q then pending[k] = nil break end
        end
    end
end

local function Release(q)
    local db = Store()
    local held = db.pending[q]
    if type(held) ~= "table" then return end
    db.pending[q] = nil
    Add(held)
end

local function OnQuestAccepted(a, b)
    -- (questLogIndex, questID) on Classic clients; (questID) on newer ones
    local q = tonumber(Plain(b))
    if not q then
        a = tonumber(Plain(a))
        if a and LogIndex(a) then
            q = a
        elseif a then
            local _, _, _, _, id = LogEntry(a)
            q = id
        end
    end
    if not q then return end
    local record = offers[q] or { k = "qd", q = q }
    offers[q] = nil
    record.k = "qa"
    local index = LogIndex(q)
    if index then
        local title, level, group = LogEntry(index)
        record.ti = record.ti or title
        record.lv = level
        record.grp = group
    end
    if Relevant(q) then Add(record) else Hold(q, record) end
end

-- Objectives done so far, per quest, to see which move on inside.
local progress = {}
local function Objectives(q, index)
    local out = {}
    if C_QuestLog and type(C_QuestLog.GetQuestObjectives) == "function" then
        local ok, list = pcall(C_QuestLog.GetQuestObjectives, q)
        if ok and type(list) == "table" then
            for i, o in ipairs(list) do
                out[i] = { type(o) == "table" and Plain(o.text) or "", type(o) == "table" and Plain(o.finished) and 1 or 0 }
            end
            return out
        end
    end
    if type(GetNumQuestLeaderBoards) == "function" and type(GetQuestLogLeaderBoard) == "function" then
        for i = 1, (tonumber(GetNumQuestLeaderBoards(index)) or 0) do
            local text, _, done = GetQuestLogLeaderBoard(i, index)
            out[i] = { Plain(text) or "", Plain(done) and 1 or 0 }
        end
    end
    return out
end

local function ScanLog()
    local map, difficulty = Instance()
    for i = 1, NumLogEntries() do
        local _, _, _, isHeader, q = LogEntry(i)
        if not isHeader and q then
            local now = Objectives(q, i)
            local before = progress[q]
            local key = {}
            for j, o in ipairs(now) do key[j] = tostring(o[1]) end
            local text = table.concat(key, "|")
            if map and before and before ~= text then
                if not flagged[q] then
                    flagged[q] = true
                    Release(q)
                end
                local objectives = {}
                for j, o in ipairs(now) do objectives[j] = o[1] end
                Add({ k = "qo", q = q, m = map, d = difficulty, ob = objectives })
            end
            progress[q] = text
        end
    end
end

local turnins = {}
local function OnQuestComplete()
    local q = GetQuestID and tonumber(Plain(GetQuestID()))
    if not q or q == 0 then return end
    local id, kind = Giver()
    turnins[q] = QuestScreen({ k = "qt", q = q, tn = id, to = kind == "object" and 1 or nil })
end

local function OnQuestTurnedIn(q, xp, money)
    q = tonumber(Plain(q))
    if not q then return end
    if not Relevant(q) then -- (handed in, never part of a dungeon: forgotten)
        turnins[q] = nil
        Store().pending[q] = nil
        return
    end
    Release(q)
    local record = turnins[q] or { k = "qt", q = q, p = Position(), m = Instance() }
    turnins[q] = nil
    record.gx = tonumber(Plain(xp))
    record.gm = tonumber(Plain(money))
    Add(record)
end

-- ------------------------------------------------------------ events
local events = CreateFrame("Frame")
for _, event in ipairs({ "LOOT_OPENED", "PLAYER_TARGET_CHANGED", "UPDATE_MOUSEOVER_UNIT", "NAME_PLATE_UNIT_ADDED",
    "INSTANCE_ENCOUNTER_ENGAGE_UNIT", "QUEST_DETAIL", "QUEST_ACCEPTED", "QUEST_COMPLETE", "QUEST_TURNED_IN",
    "QUEST_LOG_UPDATE", "PLAYER_ENTERING_WORLD" }) do
    pcall(events.RegisterEvent, events, event)
end

local scanQueued = false
local function Safe(fn, ...)
    local ok, err = pcall(fn, ...)
    if not ok then pcall(Diag, "error", err) end
end
events:SetScript("OnEvent", function(_, event, a, b, c)
    if event == "LOOT_OPENED" then
        Safe(OnLoot)
    elseif event == "PLAYER_TARGET_CHANGED" then
        Safe(ObserveUnit, "target")
    elseif event == "UPDATE_MOUSEOVER_UNIT" then
        Safe(ObserveUnit, "mouseover")
    elseif event == "NAME_PLATE_UNIT_ADDED" then
        Safe(ObserveUnit, a)
    elseif event == "INSTANCE_ENCOUNTER_ENGAGE_UNIT" then
        for i = 1, 5 do Safe(ObserveUnit, "boss" .. i) end
    elseif event == "QUEST_DETAIL" then
        Safe(OnQuestDetail, a)
    elseif event == "QUEST_ACCEPTED" then
        Safe(OnQuestAccepted, a, b)
    elseif event == "QUEST_COMPLETE" then
        Safe(OnQuestComplete)
    elseif event == "QUEST_TURNED_IN" then
        Safe(OnQuestTurnedIn, a, b, c)
    elseif event == "QUEST_LOG_UPDATE" or event == "PLAYER_ENTERING_WORLD" then
        if not scanQueued and C_Timer and C_Timer.After then
            scanQueued = true
            C_Timer.After(0.5, function()
                scanQueued = false
                Safe(ScanLog)
            end)
        end
    end
end)
