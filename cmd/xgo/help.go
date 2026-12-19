package main

const help = `
Xgo is a tool for instrumenting Go source code.

Xgo works as a drop-in replacement for these go commands: 'go build','go run' and 'go test'. 
So flags accepted by these commands are also accepted by xgo.

Usage:
    xgo <command> [arguments]

The commands are:
    build       build instrumented code, extra arguments are passed to 'go build' verbatim
    run         run instrumented code, extra arguments are passed to 'go run' verbatim
    test        test instrumented code, extra arguments are passed to 'go test' verbatim
    exec        execute a command verbatim
    version     print xgo version
    revision    print xgo revision
    upgrade     upgrade to latest version of xgo
    tool        invoke xgo tools   

Examples:
    xgo build -o main ./                         build current module
    xgo build -o main -gcflags="all=-N -l" ./    build current module with debug flags
    xgo run ./                                   run current module
    xgo test ./...                               test all test cases of current module
    xgo exec go version                          print instrumented go version
    xgo tool help                                print help for xgo tools

Examples of Trace:
    xgo test -run TestSomething --strace ./      test and collect stack trace
    xgo tool trace TestSomething.json            view collected stack trace

Examples of profiling xgo itself:
    xgo test --xgo-profile-cpuprofile xgo.cpu ./...
    go tool pprof -top xgo.cpu

The --xgo-profile-* flags profile the xgo process itself, not the test binary.
Unprefixed go test flags such as -cpuprofile still go to 'go test' and profile
the test binary.

    --xgo-profile-cpuprofile FILE            write xgo process CPU profile
    --xgo-profile-memprofile FILE            write xgo process heap profile
    --xgo-profile-memprofilerate N           set memory profiling rate
    --xgo-profile-blockprofile FILE          write xgo process block profile
    --xgo-profile-blockprofilerate N         set block profiling rate (default 1)
    --xgo-profile-mutexprofile FILE          write xgo process mutex profile
    --xgo-profile-mutexprofilefraction N     set mutex profiling fraction (default 1)
    --xgo-profile-goroutineprofile FILE      write xgo process goroutine profile
    --xgo-profile-threadcreateprofile FILE   write xgo process threadcreate profile
    --xgo-profile-trace FILE                 write xgo process execution trace (go tool trace)

Example of Test Explorer:
    xgo e                                        open test explorer, alias for xgo tool test-explorer
    xgo explorer                                 alias for xgo tool test-explorer
    xgo test-explorer                            alias for xgo tool test-explorer
    xgo tool test-explorer                       canonical command to open test-explorer

See https://github.com/xhd2015/xgo for documentation.

`
