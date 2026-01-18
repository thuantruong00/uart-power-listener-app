# Ubuntu systemd deployment

1. Build the Linux binary and copy it to the Ubuntu host.
2. Install binary, config, and unit:
```bash
sudo cp uart-power-listener /usr/local/bin/uart-power-listener
sudo install -m 0644 config.json /etc/uart-power-listener.json
sudo cp service/uart-power-listener.service /etc/systemd/system/uart-power-listener.service
```
3. Reload and start:
```bash
sudo systemctl daemon-reload
sudo systemctl enable --now uart-power-listener.service
# later
sudo systemctl restart uart-power-listener.service
sudo systemctl status uart-power-listener.service
```


###

how to get "port"
1. copy bin to Ubuntu
2. in folder source:
```bash
chmod +x < app-name >
```
3. Run app.
- Click on
- Or
```bash
./uart-power-listener
```

4. Permission
```bash
sudo chmod 666 < port >
sudo chmod 666 /dev/ttyUSB0
```
