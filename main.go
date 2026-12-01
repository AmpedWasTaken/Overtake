package main

import (
	"context"
	"os"
	"os/signal"
)

func main() {
	ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt)
	defer stop()
	info,err:=os.Stdout.Stat()
	color:=err==nil && info.Mode()&os.ModeCharDevice!=0 && os.Getenv("TERM")!="dumb"
	_,noColor:=os.LookupEnv("NO_COLOR")
	os.Exit(run(ctx,os.Args[1:],os.Stdout,os.Stderr,color&&!noColor))
}
