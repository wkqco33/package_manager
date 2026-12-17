package cmd

import "github.com/wkqco33/wcli"

// completionCmd delegates to wcli so it generates Bash/Zsh/Fish completion
// scripts from ppm's actual command tree and flags.
var completionCmd = wcli.NewCompletionCommand(rootCmd)

func init() { rootCmd.AddCommand(completionCmd) }
