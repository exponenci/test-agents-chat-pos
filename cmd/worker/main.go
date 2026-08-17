package main

import (
	"github.com/sigaziev/agents-chat-pos/internal/server"
	"log"
)

func main() {
	if err := server.Run("worker"); err != nil {
		log.Fatal(err)
	}
}
