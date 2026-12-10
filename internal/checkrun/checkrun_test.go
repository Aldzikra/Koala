package checkrun_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/aldzikra/koala/internal/checkrun"
)

func TestSplit(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    []string
	}{
		{name: "simple", command: "make test", want: []string{"make", "test"}},
		{name: "extra spaces", command: "  go   test  ./...  ", want: []string{"go", "test", "./..."}},
		{name: "double quotes", command: `go test -run "Test Thing" ./...`, want: []string{"go", "test", "-run", "Test Thing", "./..."}},
		{name: "shell program", command: `sh -c 'echo hi'`, want: nil},
		{name: "empty args", command: `tool "" arg`, want: []string{"tool", "", "arg"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkrun.Split(tc.command)
			if tc.want == nil {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestSplitRejectsShellSyntax(t *testing.T) {
	for _, command := range []string{
		"make test; rm -rf /",
		"make test | tee out",
		"make test && echo ok",
		"make test > out",
		"make test < in",
		"make $(whoami)",
		"make test &",
		"echo `date`",
		"make\ntest",
	} {
		_, err := checkrun.Split(command)
		require.ErrorIs(t, err, checkrun.ErrUnsafe, command)
	}
}

func TestSplitRejectsUnterminatedQuote(t *testing.T) {
	_, err := checkrun.Split(`go test "unfinished`)
	require.ErrorIs(t, err, checkrun.ErrQuote)
}

func TestSplitRejectsEmpty(t *testing.T) {
	_, err := checkrun.Split("   ")
	require.ErrorIs(t, err, checkrun.ErrEmpty)
}
