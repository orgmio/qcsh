package cmd

import (
    "fmt"
    "os"
)

func Execute() {
    if len(os.Args) == 1 {
        fmt.Println("Usage: qcsh [server|client] [target]")
        return
    }

    if os.Args[1] == "server" {
        fmt.Println("Run server mode, starting server...")
        return
    }

    fmt.Println("Run client mode, target:", os.Args[1])
}