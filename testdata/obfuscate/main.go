package main

/*
extern int increment(int);
static int callGo(int value) { return increment(value); }
*/
import "C"

import (
	"fmt"
	"runtime"
)

//export increment
func increment(value C.int) C.int {
	runtime.GC()

	return value + 1
}

//go:noinline
func probe() {
	pc, file, _, ok := runtime.Caller(0)
	if !ok || C.callGo(41) != 42 {
		panic("CGO callback or caller lookup failed")
	}

	fmt.Println(runtime.FuncForPC(pc).Name(), file)
}

func main() {
	probe()
}
