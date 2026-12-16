package compute

import (
	"errors"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/sshcmd"
)

const cpShortDesc = "Copy files to or from a machine"

const cpLongDesc = `Copy files to or from a machine with scp. Write the machine's side as
ID:PATH. Pass -r to copy a directory.`

type cpCommander struct {
	conn      sshConnection
	recursive bool
	id        string
	src, dst  string
	upload    bool
}

// NewCpCmd copies files to or from a machine.
func NewCpCmd() *naja.Command { return newCpCmd(&cpCommander{}) }

func newCpCmd(cmder *cpCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "cp SRC DST",
		Short: cpShortDesc,
		Long:  cpLongDesc,
		Example: `  hb compute cp train.py ID:
  hb compute cp -r ID:checkpoints ./checkpoints`,
		Args: naja.ExactArgs(2),
		PreRunE: func(cmd *naja.Command, args []string) error {
			return cmder.prepare(cmd, args[0], args[1])
		},
		RunE: func(cmd *naja.Command, _ []string) error {
			return cmder.run(cmd)
		},
	}
	cmder.conn.addFlags(cmd)
	cmd.Flags().NewVarP(&cmder.recursive, "recursive", "r", false, "copy directories")
	return cmd
}

func (c *cpCommander) prepare(cmd *naja.Command, src, dst string) error {
	srcID, srcPath, srcRemote := splitRemote(src)
	dstID, dstPath, dstRemote := splitRemote(dst)
	switch {
	case srcRemote == dstRemote:
		return errors.New("one of <src> and <dst> must be <machine-id>:<path> and the other a local path")
	case srcRemote:
		c.id, c.src, c.dst, c.upload = srcID, srcPath, dst, false
	default:
		c.id, c.src, c.dst, c.upload = dstID, src, dstPath, true
	}
	return c.conn.prepare(cmd, "scp")
}

func (c *cpCommander) run(cmd *naja.Command) error {
	ep, err := c.conn.endpoint(cmd.Context(), c.id)
	if err != nil {
		return err
	}
	opts, err := c.conn.options(true)
	if err != nil {
		return err
	}
	src, dst := sshcmd.Remote(ep, c.src), c.dst
	if c.upload {
		src, dst = c.src, sshcmd.Remote(ep, c.dst)
	}
	return c.conn.run(cmd, sshcmd.SCP(ep, opts, c.recursive, src, dst))
}

// splitRemote reads <machine-id>:<path>. Like scp, a colon after a slash is
// part of a local path, so ./a:b stays local.
func splitRemote(arg string) (id, path string, remote bool) {
	id, path, found := strings.Cut(arg, ":")
	if !found || id == "" || strings.Contains(id, "/") {
		return "", arg, false
	}
	return id, path, true
}
