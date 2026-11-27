# Dungeon Journal Companion

A small app for players of WoW Forever who want to help the Dungeon Journal addon. It sends what its recorder addon notes inside dungeons and raids (loot, creature levels, dungeon quests) to foreverjournal.pro, so the journal's data can be checked against what players really see.

## What it does on your computer

- Copies itself into its own folder (`%AppData%\DungeonJournalCompanion` on Windows, `~/Library/Application Support/DungeonJournalCompanion` on a Mac). If you leave "Start with my computer" on, it starts from there when you log in.
- Puts the recorder addon (`ForeverDungeonJournalCompanion`) next to Dungeon Journal in WoW Forever's AddOns folder.
- After WoW saves (logout, `/reload` or a disconnect), reads the recorder's saved file and sends the new records to `https://foreverjournal.pro/api/collect`.
- Shows its page on `http://127.0.0.1:47811`, for your computer only, and an icon next to the clock on Windows.

It never touches the running game: it doesn't read the game's memory, inject anything, or press keys or click for you.

## What is sent

Only dungeon and raid data: corpses and chests opened with their items (each item's name and rarity as the loot window shows it), the mob's name, kills, creature levels and ranks, and dungeon quests (giver, turn-in, objectives, rewards). No character names, realms or account names. Each install has a random ID, so bad data can be blocked without knowing who sent it.

## Files

- `main.go` starts the app, installs it, takes over from an older copy.
- `app.go` watches the saved files and sends new records (300 per request, retries from 30 seconds up to 15 minutes).
- `records.go` reads the saved file and checks each record the same way the site does.
- `wow.go`, `addon.go` find WoW Forever and install the recorder addon (`addon/`).
- `ui.go`, `ui/index.html` the app's page.
- `tray_windows.go` the icon next to the clock on Windows (Open, Pause/Resume, Quit).
- `platform_*.go` start with the computer, open the browser, find WoW in the registry.

## Build

The Windows icon, name and version come from `rsrc_windows_amd64.syso`, made from `icon/app.rc`:

    x86_64-w64-mingw32-windres --preprocessor=cat -O coff -o rsrc_windows_amd64.syso icon/app.rc   (run inside icon/, then move it up)

Then:

    GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o DungeonJournalCompanion.exe .
    GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o DungeonJournalCompanion .

Tests: `go test ./...`
