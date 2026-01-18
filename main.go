package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"go.bug.st/serial"
)

type Config struct {
	IsShutdown bool             `json:"is_shutdown"`
	Serial     SerialConfig     `json:"serial"`
	Commands   []CommandMapping `json:"commands"`
}

type SerialConfig struct {
	Port        string `json:"port"`
	BaudRate    int    `json:"baud_rate"`
	ReadTimeout string `json:"read_timeout"`
}

type CommandMapping struct {
	Trigger     string `json:"trigger"`
	Exec        string `json:"exec"`
	Description string `json:"description"`
	Platform    string `json:"platform,omitempty"`
}

type portSnapshot struct {
	GeneratedAt time.Time `json:"generated_at"`
	Ports       []string  `json:"ports"`
}

func main() {
	var (
		configPath string
		portsJSON  string
	)

	flag.StringVar(&configPath, "config", "config.json", "Path to the configuration file")
	flag.StringVar(&portsJSON, "ports", "ports.json", "Path to write the detected ports snapshot")
	flag.Parse()

	cfg, err := loadOrCreateConfig(configPath)
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	if cfg.Serial.Port == "" {
		log.Printf("serial.port is empty, scanning and writing to %s", portsJSON)
		if err := scanAndWritePorts(cfg.Serial, portsJSON); err != nil {
			log.Fatalf("scan ports: %v", err)
		}
		log.Printf("update %s with the desired port and restart", configPath)
		return
	}

	if err := listenSerial(cfg); err != nil {
		log.Fatalf("serial listener: %v", err)
	}
}

func loadOrCreateConfig(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	raw, err := os.ReadFile(abs)
	if err != nil {
		cfg := defaultConfig()
		if writeErr := saveConfig(abs, cfg); writeErr != nil {
			return nil, fmt.Errorf("create default config: %w", writeErr)
		}
		return cfg, nil
	}

	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	return &cfg, nil
}

func saveConfig(path string, cfg *Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}

func defaultConfig() *Config {
	return &Config{
		IsShutdown: true,
		Serial: SerialConfig{
			Port:        "",
			BaudRate:    115200,
			ReadTimeout: "750ms",
		},
		Commands: []CommandMapping{
			{Trigger: "SD", Exec: "sudo shutdown -h now", Description: "Power down host (Ubuntu)", Platform: "linux"},
			{Trigger: "SD", Exec: "shutdown /s /t 1", Description: "Power down host (Windows)", Platform: "windows"},
		},
	}
}

func scanAndWritePorts(serial SerialConfig, portPath string) error {
	ports, err := detectPorts()
	if err != nil {
		return err
	}

	for i, p := range ports {
		ports[i] = canonicalPortName(p)
	}

	payload := portSnapshot{
		GeneratedAt: time.Now().UTC(),
		Ports:       ports,
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(portPath, data, 0o644)
}

func detectPorts() ([]string, error) {
	base, err := serial.GetPortsList()
	if err != nil {
		return nil, fmt.Errorf("list ports: %w", err)
	}
	if base == nil {
		base = []string{}
	}

	if runtime.GOOS == "windows" {
		psPorts, err := queryWindowsPortsViaPowerShell()
		if err != nil {
			log.Printf("powershell scan failed: %v", err)
		} else {
			base = append(base, psPorts...)
		}

		pnpPorts, err := queryWindowsPortsViaPnP()
		if err != nil {
			log.Printf("pnp scan failed: %v", err)
		} else {
			base = append(base, pnpPorts...)
		}
	}

	unique := make(map[string]struct{}, len(base))
	for _, port := range base {
		port = strings.TrimSpace(port)
		if port == "" {
			continue
		}
		unique[port] = struct{}{}
	}

	ports := make([]string, 0, len(unique))
	for port := range unique {
		ports = append(ports, port)
	}
	sort.Strings(ports)
	return ports, nil
}

func queryWindowsPortsViaPowerShell() ([]string, error) {
	script := `[System.Management.ManagementObjectSearcher]::new('SELECT * FROM Win32_SerialPort').Get() | ForEach-Object { $_.DeviceID }`
	cmd := exec.Command("powershell", "-NoProfile", "-Command", script)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stdout
	if err := cmd.Run(); err != nil {
		return nil, err
	}

	lines := strings.Split(stdout.String(), "\n")
	ports := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		ports = append(ports, line)
	}
	return ports, nil
}

func queryWindowsPortsViaPnP() ([]string, error) {
	script := `Get-PnpDevice -Class Ports -PresentOnly | ForEach-Object { $_.FriendlyName }`
	cmd := exec.Command("powershell", "-NoProfile", "-Command", script)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stdout
	if err := cmd.Run(); err != nil {
		return nil, err
	}

	re := regexp.MustCompile(`(?i)(COM[0-9]+)`)
	lines := strings.Split(stdout.String(), "\n")
	var ports []string
	for _, line := range lines {
		match := re.FindStringSubmatch(line)
		if len(match) == 0 {
			continue
		}
		ports = append(ports, strings.ToUpper(match[1]))
	}
	return ports, nil
}

func canonicalPortName(name string) string {
	if runtime.GOOS == "windows" {
		upper := strings.ToUpper(strings.TrimSpace(name))
		if strings.HasPrefix(upper, "COM") {
			return "/dev/tty" + upper
		}
	}
	return name
}

func resolvePortName(name string) string {
	if runtime.GOOS == "windows" {
		if strings.HasPrefix(strings.ToLower(name), "/dev/tty") {
			return strings.ToUpper(strings.TrimPrefix(name, "/dev/tty"))
		}
	}
	return name
}

func listenSerial(cfg *Config) error {
	device := resolvePortName(cfg.Serial.Port)
	if strings.TrimSpace(device) == "" {
		return fmt.Errorf("serial port name resolved to empty string")
	}

	mode := &serial.Mode{
		BaudRate: cfg.Serial.BaudRate,
	}

	port, err := serial.Open(device, mode)
	if err != nil {
		return fmt.Errorf("open serial port %s: %w", device, err)
	}
	defer port.Close()

	log.Printf("listening on %s (device %s, baud %d)", cfg.Serial.Port, device, cfg.Serial.BaudRate)

	reader := bufio.NewReader(port)
	triggerMap := make(map[string]CommandMapping, len(cfg.Commands))
	hostPlatform := runtime.GOOS
	for _, cmd := range cfg.Commands {
		key := strings.ToUpper(strings.TrimSpace(cmd.Trigger))
		if key == "" {
			continue
		}
		if cmd.Platform != "" && strings.ToLower(cmd.Platform) != hostPlatform {
			continue
		}
		triggerMap[key] = cmd
	}

	execEnabled := cfg.IsShutdown
	if !execEnabled {
		log.Printf("is_shutdown=false, commands will be logged but not executed")
	}

	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				continue
			}
			return fmt.Errorf("serial read: %w", err)
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fmt.Printf("UART> %s\n", line)

		if cmd, ok := triggerMap[strings.ToUpper(line)]; ok {
			if !execEnabled {
				log.Printf("Skipping command %s because is_shutdown=false", cmd.Trigger)
				continue
			}
			if err := executeCommand(cmd.Exec); err != nil {
				log.Printf("command %s failed: %v", cmd.Trigger, err)
			} else {
				log.Printf("command %s executed successfully", cmd.Trigger)
			}
		}
	}
}

func executeCommand(statement string) error {
	statement = strings.TrimSpace(statement)
	if statement == "" {
		return fmt.Errorf("empty exec command")
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", statement)
	} else {
		cmd = exec.Command("bash", "-c", statement)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
