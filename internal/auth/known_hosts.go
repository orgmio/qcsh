package auth

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 每行保存一个地址和对应的公钥指纹。
func VerifyHost(path, address, fingerprint string, input *bufio.Reader) error {
	if strings.ContainsAny(address, " \r\n\t") {
		return fmt.Errorf("invalid address %q", address)
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 2 {
			return fmt.Errorf("invalid entry in %s", path)
		}
		if fields[0] == address {
			if fields[1] != fingerprint {
				if err := confirmChangedKey(address, fields[1], fingerprint, input); err != nil {
					return err
				}
				lines[i] = address + " " + fingerprint
				return replaceKnownHosts(path, data, strings.Join(lines, "\n"))
			}
			return nil
		}
	}

	if input == nil {
		return fmt.Errorf("verify new host %s from a terminal first", address)
	}
	fmt.Fprintf(os.Stderr, "Unknown host %q\nVerify server key: %s\n", address, fingerprint)
	if err := confirmKey(input, "Trust this key? [Y/n] "); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if len(data) > 0 && data[len(data)-1] != '\n' {
		address = "\n" + address
	}
	_, err = fmt.Fprintln(file, address, fingerprint)
	return err
}

// 在同一目录写好新文件，避免写入失败时损坏原文件。
func replaceKnownHosts(path string, original []byte, updated string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".known_hosts-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(updated)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// 用户确认期间可能有其他连接更新了记录。
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return fmt.Errorf("%s changed during confirmation, please retry", path)
	}
	return os.Rename(file.Name(), path)
}

func confirmChangedKey(address, saved, received string, input *bufio.Reader) error {
	if input == nil {
		return fmt.Errorf("server key changed for %s, terminal confirmation required", address)
	}
	fmt.Fprintf(os.Stderr, "WARNING: Server key changed for %s. This could be an impersonation attempt.\nSaved:    %s\nReceived: %s\n", address, saved, received)
	return confirmKey(input, "Replace the saved key and continue? [Y/n] ")
}

func confirmKey(input *bufio.Reader, prompt string) error {
	for {
		fmt.Fprint(os.Stderr, prompt)
		answer, err := input.ReadString('\n')
		if err != nil {
			return fmt.Errorf("server key not accepted: %w", err)
		}
		switch strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(answer, "\n"), "\r")) {
		case "", "y", "yes":
			return nil
		case "n", "no":
			return fmt.Errorf("server key not accepted")
		}
	}
}
