package dockerfile

import (
	"reflect"
	"testing"
)

func TestParseBasicSample(t *testing.T) {
	src := `FROM alpine:3.20
COPY hello.txt /app/hello.txt
RUN cat /app/hello.txt
CMD ["cat", "/app/hello.txt"]
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Stages) != 1 {
		t.Fatalf("stages = %d, want 1", len(f.Stages))
	}
	st := f.Stages[0]
	if st.Base != "alpine:3.20" {
		t.Errorf("base = %q", st.Base)
	}
	if len(st.Instructions) != 3 {
		t.Fatalf("instructions = %d, want 3", len(st.Instructions))
	}
	copyIn := st.Instructions[0]
	if copyIn.Keyword != "COPY" || copyIn.Args != "hello.txt /app/hello.txt" {
		t.Errorf("copy = %+v", copyIn)
	}
	if st.Instructions[1].Keyword != "RUN" || st.Instructions[1].Args != "cat /app/hello.txt" {
		t.Errorf("run = %+v", st.Instructions[1])
	}
	cmd := st.Instructions[2]
	if cmd.Keyword != "CMD" || !reflect.DeepEqual(cmd.JSON, []string{"cat", "/app/hello.txt"}) {
		t.Errorf("cmd = %+v", cmd)
	}
	if cmd.Args != `["cat", "/app/hello.txt"]` {
		t.Errorf("cmd raw args = %q", cmd.Args)
	}
}

func TestParseContinuationsAndComments(t *testing.T) {
	src := `# leading comment
FROM alpine:3.20
RUN set -eux; \
    # a comment inside the continuation
    apk add --no-cache curl; \
    echo done
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	run := f.Stages[0].Instructions[0]
	want := "set -eux;     apk add --no-cache curl;     echo done"
	if run.Args != want {
		t.Errorf("args = %q, want %q", run.Args, want)
	}
	if run.Line != 3 {
		t.Errorf("line = %d, want 3", run.Line)
	}
}

func TestParseCaseInsensitiveKeywords(t *testing.T) {
	f, err := Parse("from alpine\nrun echo hi\ncopy a b\n")
	if err != nil {
		t.Fatal(err)
	}
	ins := f.Stages[0].Instructions
	if ins[0].Keyword != "RUN" || ins[1].Keyword != "COPY" {
		t.Errorf("keywords = %q, %q", ins[0].Keyword, ins[1].Keyword)
	}
}

func TestParseFlags(t *testing.T) {
	src := `FROM --platform=linux/arm64 alpine:3.20 AS Builder
COPY --chown=1000:1000 --chmod=755 src/ /app/
COPY --from=builder --link /out/bin /bin/app
RUN --mount=type=cache,target=/root/.cache go build ./...
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	st := f.Stages[0]
	if st.Name != "Builder" || st.Platform != "linux/arm64" || st.Base != "alpine:3.20" {
		t.Errorf("stage = %+v", st)
	}
	c1 := st.Instructions[0]
	if c1.Args != "src/ /app/" || len(c1.Flags) != 2 {
		t.Errorf("copy1 = %+v", c1)
	}
	if v, ok := c1.Flag("chown"); !ok || v != "1000:1000" {
		t.Errorf("chown = %q, %v", v, ok)
	}
	c2 := st.Instructions[1]
	if v, ok := c2.Flag("from"); !ok || v != "builder" {
		t.Errorf("from = %q, %v", v, ok)
	}
	if v, ok := c2.Flag("link"); !ok || v != "" {
		t.Errorf("link = %q, %v", v, ok)
	}
	run := st.Instructions[2]
	if run.Args != "go build ./..." || len(run.Flags) != 1 {
		t.Errorf("run = %+v", run)
	}
}

func TestParseMultiStage(t *testing.T) {
	src := `FROM golang:1.24 AS build
WORKDIR /src
COPY . .
RUN go build -o /out/app .

FROM scratch
COPY --from=build /out/app /app
ENTRYPOINT ["/app"]
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Stages) != 2 {
		t.Fatalf("stages = %d, want 2", len(f.Stages))
	}
	if f.StageByName("BUILD") != &f.Stages[0] {
		t.Errorf("StageByName lookup failed")
	}
	if f.Stages[1].Base != "scratch" || f.Stages[1].Index != 1 {
		t.Errorf("stage 2 = %+v", f.Stages[1])
	}
}

func TestParseEscapeDirective(t *testing.T) {
	src := "# syntax=docker/dockerfile:1\n# escape=`\nFROM alpine\nRUN echo a `\n    && echo b\n"
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if f.Escape != '`' {
		t.Fatalf("escape = %q", f.Escape)
	}
	run := f.Stages[0].Instructions[0]
	if run.Args != "echo a     && echo b" {
		t.Errorf("args = %q", run.Args)
	}
	if run.Line != 4 {
		t.Errorf("line = %d, want 4", run.Line)
	}
}

func TestParseGlobalArg(t *testing.T) {
	src := `ARG GO_VERSION=1.24
FROM golang:${GO_VERSION}
RUN go version
`
	f, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.GlobalArgs) != 1 || f.GlobalArgs[0].Args != "GO_VERSION=1.24" {
		t.Errorf("global args = %+v", f.GlobalArgs)
	}
	if len(f.Stages) != 1 {
		t.Fatalf("stages = %d", len(f.Stages))
	}
}

func TestParseShellFallbackForBracketSyntax(t *testing.T) {
	f, err := Parse("FROM alpine\nRUN [ -f /x ] && echo yes\n")
	if err != nil {
		t.Fatal(err)
	}
	run := f.Stages[0].Instructions[0]
	if run.JSON != nil {
		t.Errorf("json = %#v, want nil", run.JSON)
	}
	if run.Args != "[ -f /x ] && echo yes" {
		t.Errorf("args = %q", run.Args)
	}
}

func TestParseErrors(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{"empty", ""},
		{"no from", "RUN echo hi\n"},
		{"instruction before from", "COPY a b\nFROM alpine\n"},
		{"from missing image", "FROM\n"},
		{"from extra tokens", "FROM alpine AS a b\n"},
		{"duplicate stage", "FROM alpine AS a\nFROM busybox AS A\n"},
		{"comment only", "# just a comment\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Parse(tc.src); err == nil {
				t.Fatalf("expected error for %q", tc.src)
			}
		})
	}
}
