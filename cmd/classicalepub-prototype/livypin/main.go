// PROTOTYPE, throwaway: pins Livy's two OLA members by Range from Zenodo,
// fills the prototype's source cache and prints a scratch Definition. Livy is
// not in the catalog (ADR 0132), so this stands in for a manifest entry.
// Wayfinder ticket "Generate Livy as one classical EPUB and measure it on
// KOReader" (#3384). Never merge.
//
// Usage: go run ./cmd/classicalepub-prototype/livypin -cache DIR > livy.json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/olaarchive"
)

type rangeReader struct{ url string }

func (r rangeReader) ReadAt(p []byte, off int64) (int, error) {
	req, err := http.NewRequest(http.MethodGet, r.url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range %d: %s", off, resp.Status)
	}
	return io.ReadFull(resp.Body, p)
}

func main() {
	cache := flag.String("cache", "", "source cache directory")
	flag.Parse()
	layers, err := classical.ParseLayers(classical.LayersJSON)
	check(err)
	layer, _ := layers.Layer("ola-v0.2.0")
	ra := rangeReader{layer.ArchiveURL}
	dir, err := olaarchive.ReadDirectory(ra, layer.ArchiveSize)
	check(err)
	const work = "phi0914.phi001.perseus-lat2"
	conllu, conlluData, err := dir.PinNested(ra, layer.ArchiveSize, "opera_latina_adnotata_v0.2.0/workspace/conllu.zip",
		"conllu/sentence-seg.ola."+work+".tok01_sentence-seg01.predicted.conllu")
	check(err)
	cts, ctsData, err := dir.PinNested(ra, layer.ArchiveSize, "opera_latina_adnotata_v0.2.0/workspace/ola.zip",
		"ola/ola_v0.2.0_1/"+work+"/ola."+work+".tok01_cts01.xml")
	check(err)
	check(os.MkdirAll(*cache, 0o755))
	check(os.WriteFile(filepath.Join(*cache, conllu.SHA256), conlluData, 0o644))
	check(os.WriteFile(filepath.Join(*cache, cts.SHA256), ctsData, 0o644))
	def := classical.Definition{
		Key: "livy-ab-urbe-condita", WorkKey: "livy-ab-urbe-condita",
		WorkTitle: "The History of Rome", WorkAuthor: "Livy", OriginalTitle: "Ab Urbe Condita",
		EditionKey: "livy-ab-urbe-condita-weissenborn-mueller", EditionLabel: "Weissenborn and Mueller",
		Language: "la", ConstituentBooks: 35, CitationStart: "1.pr.1", CitationEnd: "45.44.21", WordCount: 518255,
		Source: classical.SourcePin{
			Layer: "ola-v0.2.0", FileName: conllu.Name, Size: conllu.Size, SHA256: conllu.SHA256,
			Format: classical.SourceFormatOLACoNLLU, Members: []classical.ArchiveMember{conllu, cts},
		},
		InterpretationVersion: "ola-agdt-syntax/2", Revision: 1,
	}
	out, err := json.Marshal(def)
	check(err)
	fmt.Println(string(out))
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
