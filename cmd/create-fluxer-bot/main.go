// create-fluxer-bot makes a folder with a small bot to start from.
package main

import (
	"bufio"
	"cmp"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
)

//go:embed template
var template embed.FS

// Files that would change this repository itself if they had their real names here.
var realNames = map[string]string{"env": ".env", "gitignore": ".gitignore"}

const library = "github.com/aethuel/fluxergo"

func main() {
	noInstall := flag.Bool("no-install", false, "only write the files, do not download fluxergo")
	flag.Usage = func() {
		_, _ = fmt.Fprintln(flag.CommandLine.Output(), "usage: create-fluxer-bot [-no-install] [folder]")
		flag.PrintDefaults()
	}
	flag.Parse()
	folder := flag.Arg(0)
	if folder == "" {
		folder = ask("Name of the folder", "my-bot")
	}
	if err := create(folder, !*noInstall); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func ask(question, otherwise string) string {
	fmt.Printf("%s (%s): ", question, otherwise)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return cmp.Or(strings.TrimSpace(line), otherwise)
}

func create(folder string, install bool) error {
	root, err := filepath.Abs(folder)
	if err != nil {
		return err
	}
	if list, err := os.ReadDir(root); err == nil && len(list) > 0 {
		return fmt.Errorf("the folder %s is not empty", root)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	name := moduleName(filepath.Base(root))
	fmt.Println("Creating", name, "in", root)
	err = fs.WalkDir(template, "template", func(from string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := template.ReadFile(from)
		if err != nil {
			return err
		}
		file := path.Base(from)
		to := filepath.Join(root, cmp.Or(realNames[file], file))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if file == "env" { // the token is nobody else's business
			mode = 0o600
		}
		return os.WriteFile(to, []byte(strings.ReplaceAll(string(data), "[NAME]", name)), mode)
	})
	if err != nil {
		return err
	}
	if install {
		for _, args := range [][]string{{"mod", "init", name}, {"get", library + "@" + version()}, {"mod", "tidy"}} {
			cmd := exec.Command("go", args...)
			cmd.Dir, cmd.Stdout, cmd.Stderr = root, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
			}
		}
	}
	fmt.Printf("\nDone! Next:\n\n  cd %s\n", folder)
	if !install {
		fmt.Printf("  go mod init %s\n  go mod tidy\n", name)
	}
	fmt.Println("  put the token of your bot into the file .env\n  go run .\n\nHow to get a token: https://github.com/aethuel/fluxergo/wiki/Getting-Started")
	return nil
}

var notInNames = regexp.MustCompile(`[^a-z0-9._-]+`)

func moduleName(folder string) string {
	return cmp.Or(strings.Trim(notInNames.ReplaceAllString(strings.ToLower(folder), "-"), "-."), "bot")
}

// version is the one this program belongs to, so that both fit together.
func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Path == library && strings.HasPrefix(info.Main.Version, "v") {
		return info.Main.Version
	}
	return "latest"
}
