package protocol

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func StreamTar(ctx context.Context, paths []string, compress bool, w io.Writer) error {
	var out io.Writer = w
	var gz *gzip.Writer
	if compress {
		gz = gzip.NewWriter(w)
		out = gz
	}

	tw := tar.NewWriter(out)
	for _, root := range paths {
		cleanRoot := filepath.Clean(root)
		info, err := os.Stat(cleanRoot)
		if err != nil {
			_ = tw.Close()
			if gz != nil {
				_ = gz.Close()
			}
			return err
		}

		parentDir := filepath.Dir(cleanRoot)
		if !info.IsDir() {
			if err := writeTarFile(ctx, tw, cleanRoot, filepath.Base(cleanRoot), info); err != nil {
				_ = tw.Close()
				if gz != nil {
					_ = gz.Close()
				}
				return err
			}
			continue
		}

		err = filepath.WalkDir(cleanRoot, func(cur string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(parentDir, cur)
			if err != nil {
				return err
			}
			tarName := filepath.ToSlash(rel)
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if d.IsDir() {
				hdr, err := tar.FileInfoHeader(fi, "")
				if err != nil {
					return err
				}
				hdr.Name = strings.TrimSuffix(tarName, "/") + "/"
				return tw.WriteHeader(hdr)
			}
			if fi.Mode().IsRegular() {
				return writeTarFile(ctx, tw, cur, tarName, fi)
			}
			return nil
		})
		if err != nil {
			_ = tw.Close()
			if gz != nil {
				_ = gz.Close()
			}
			return err
		}
	}

	if err := tw.Close(); err != nil {
		if gz != nil {
			_ = gz.Close()
		}
		return err
	}
	if gz != nil {
		return gz.Close()
	}
	return nil
}

func writeTarFile(ctx context.Context, tw *tar.Writer, fullPath, tarName string, info os.FileInfo) error {
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = tarName
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return err
	}
	defer f.Close()

	buf := make([]byte, 64*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			if _, werr := tw.Write(buf[:n]); werr != nil {
				return werr
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func ExtractTar(ctx context.Context, r io.Reader, compressed bool, destDir string, onBytes func(int64)) error {
	src := r
	if compressed {
		gz, err := gzip.NewReader(r)
		if err != nil {
			return fmt.Errorf("open gzip stream: %w", err)
		}
		defer gz.Close()
		src = gz
	}

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	tr := tar.NewReader(src)
	buf := make([]byte, 64*1024)
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}

		target, err := SafeJoin(destDir, hdr.Name)
		if err != nil {
			return fmt.Errorf("unsafe archive entry %q: %w", hdr.Name, err)
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o666|0o600)
			if err != nil {
				return err
			}
			var copyErr error
			for {
				if ctx.Err() != nil {
					copyErr = ctx.Err()
					break
				}
				n, rerr := tr.Read(buf)
				if n > 0 {
					if _, werr := f.Write(buf[:n]); werr != nil {
						copyErr = werr
						break
					}
					if onBytes != nil {
						onBytes(int64(n))
					}
				}
				if rerr == io.EOF {
					break
				}
				if rerr != nil {
					copyErr = rerr
					break
				}
			}
			if closeErr := f.Close(); closeErr != nil && copyErr == nil {
				copyErr = closeErr
			}
			if copyErr != nil {
				return copyErr
			}
		default:
			return fmt.Errorf("unsupported archive entry type %q for %q", hdr.Typeflag, hdr.Name)
		}
	}
}
