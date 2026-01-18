# UART Power Listener Quick Commands

## Run in development (shows UART output and executes commands)
```bash
go run . -config config.json
go run main.go
```

## Build Windows executable (run on Windows host)
```powershell
cd go/uart-power-listener
go build -o bin/uart-power-listener.exe .
```

## Build Ubuntu binary from Windows (cross-compile)
```powershell
cd go/uart-power-listener
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/uart-power-listener

```
Copy `bin/uart-power-listener` and `config.json` to Ubuntu, then run `./uart-power-listener -config config.json`.