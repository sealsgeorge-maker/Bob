package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/sirupsen/logrus"

	"gitlab.com/gitlab-org/gitlab-runner/helpers/sts"
)

const (
	port = 9876
)

var (
	path = flag.String("path", "/tmp/test", "path to upload artifacts")
)

type dummyProvenance struct {
	Entries []dummyProvenanceEntry `json:"entries"`
}

type dummyProvenanceEntry struct {
	FileName string `json:"file_name"`
	Checksum string `json:"checksum"`
}

type dialer struct {
	network string
	address string
}

func (d *dialer) DialContext(_ context.Context, addr string) (net.Conn, error) {
	return net.Dial(d.network, d.address)
}

func main() {
	flag.Parse()

	ctx, cancelFn := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancelFn()

	log := logrus.New()
	log.SetLevel(logrus.DebugLevel)
	log.SetOutput(os.Stderr)

	checksum := generateProvenance(log)

	d := &dialer{
		network: "tcp",
		address: "localhost:9876",
	}

	c, err := sts.NewClient(log, d)
	if err != nil {
		log.WithError(err).Fatal("Failed to create STS client")
	}

	log.Info("Requesting signature from STS")
	signedData, err := c.Sign(ctx, checksum)
	if err != nil {
		log.WithError(err).Fatal("Failed to sign checksum with STS")
	}

	jws := string(signedData)

	fmt.Printf("Calculated provenance file checksum: %x\n", checksum)
	fmt.Printf("JWS: %s\n", jws)
	fmt.Println()

	jwsParts := strings.Split(jws, ".")

	jwsHeader, err := io.ReadAll(base64.NewDecoder(base64.RawURLEncoding, strings.NewReader(jwsParts[0])))
	if err != nil {
		log.WithError(err).Fatal("Failed to decode JWS header")
	}

	jwsPayload, err := io.ReadAll(base64.NewDecoder(base64.RawURLEncoding, strings.NewReader(jwsParts[1])))
	if err != nil {
		log.WithError(err).Fatal("Failed to decode JWS payload")
	}

	fmt.Println("Parts:")
	fmt.Printf("   Header: %s\n", jwsHeader)
	fmt.Printf("  Payload: %x\n", jwsPayload)
	fmt.Printf("Signature: %s\n", jwsParts[2])
}

func generateProvenance(log logrus.FieldLogger) []byte {
	log.WithField("path", *path).Info("Building dummy provenance file for fake artifacts")

	var provenance dummyProvenance
	err := filepath.WalkDir(*path, func(path string, d fs.DirEntry, err error) error {
		if d.IsDir() {
			return nil
		}

		l := log.WithField("file", path)

		l.Info("Calculating checksum for file")
		f, err := os.Open(path)
		if err != nil {
			return fmt.Errorf("opening file %s: %w", path, err)
		}
		defer f.Close()

		h := sha256.New()
		_, err = io.Copy(h, f)
		if err != nil {
			return fmt.Errorf("reading file %s: %w", path, err)
		}

		var checksumBytes [sha256.Size]byte
		h.Sum(checksumBytes[:0])
		checksum := fmt.Sprintf("%x", checksumBytes)

		l.WithField("checksum", checksum).Info("Checksum calculated")
		provenance.Entries = append(provenance.Entries, dummyProvenanceEntry{
			FileName: d.Name(),
			Checksum: checksum,
		})

		return nil
	})
	if err != nil {
		log.WithField("path", *path).WithError(err).Fatal("Failed to scan artifacts directory")
	}

	pPath := filepath.Join(*path, "provenance.json")
	plog := log.WithField("path", pPath)
	plog.Info("JSON encoding provenance file")

	out, err := os.Create(pPath)
	if err != nil {
		plog.WithError(err).Fatal("Failed to create provenance file")
	}
	defer out.Close()

	err = json.NewEncoder(out).Encode(provenance)
	if err != nil {
		plog.WithError(err).Fatal("Failed to encode provenance file")
	}

	err = out.Sync()
	if err != nil {
		plog.WithError(err).Fatal("Failed to sync provenance file")
	}

	_, err = out.Seek(0, io.SeekStart)
	if err != nil {
		plog.WithError(err).Fatal("Failed to seek provenance file back to 0")
	}

	h := sha256.New()
	_, err = io.Copy(h, out)
	if err != nil {
		plog.WithError(err).Fatal("Failed to calculate provenance file checksum")
	}

	var pChecksum [sha256.Size]byte
	h.Sum(pChecksum[:0])

	plog.WithField("checksum", fmt.Sprintf("%x", pChecksum)).Info("Calculated provenance file checksum")

	err = out.Close()
	if err != nil {
		plog.WithError(err).Fatal("Failed to close provenance file")
	}

	return pChecksum[:]
}
