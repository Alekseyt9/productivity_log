# Productivity Log

Local productivity pattern tracker written in Go with a small static frontend and SQLite storage.

## Run

```powershell
go run .
```

Then open http://127.0.0.1:8080/static/.

On Windows, `start-productivity.ps1` starts the app and opens the browser.

## Data

Runtime data is stored in `productivity.sqlite`. The database file is intentionally ignored by git.
