package uploads_test

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
)

type node struct {
	account string
	id      string
}

func body(nodes ...node) map[string]any {
	items := make([]map[string]string, 0, len(nodes))
	for _, n := range nodes {
		items = append(items, map[string]string{"accountId": n.account, "nodeId": n.id})
	}

	return map[string]any{"items": items}
}

func openZip(t *testing.T, data string) (*zip.Reader, map[string][]byte) {
	t.Helper()

	reader, err := zip.NewReader(bytes.NewReader([]byte(data)), int64(len(data)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}

	contents := map[string][]byte{}

	for _, file := range reader.File {
		if file.Method != zip.Store {
			t.Errorf("%s uses method %d, want Store", file.Name, file.Method)
		}

		stream, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}

		content, err := io.ReadAll(stream)
		stream.Close()

		if err != nil {
			t.Fatalf("%s: %v", file.Name, err)
		}

		contents[file.Name] = content
	}

	return reader, contents
}

func names(reader *zip.Reader) []string {
	out := make([]string, 0, len(reader.File))
	for _, file := range reader.File {
		out = append(out, file.Name)
	}

	return out
}

func TestZipFilesAndFolders(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	single := sample(70_000)
	deep := sample(200_001)

	one := alpha.AddFile("", "satu.txt", single, 1_700_000_000)
	folder := alpha.AddFolder("", "Proyek")
	alpha.AddFile(folder, "b.bin", deep, 0)
	alpha.AddFile(folder, "kosong.txt", nil, 0)
	inner := alpha.AddFolder(folder, "Dalam")
	alpha.AddFile(inner, "c.txt", []byte("halo dunia"), 0)
	alpha.AddFolder(folder, "FolderKosong")
	other := beta.AddFile("", "lain.txt", []byte("dari beta"), 0)

	res := f.client.PostJSON("/api/files/zip", body(node{"h-alpha", one}, node{"h-alpha", folder}, node{"h-beta", other})).AssertOK()

	if got := res.Header.Get("Content-Type"); got != "application/zip" {
		t.Errorf("content type = %q", got)
	}

	if got := res.Header.Get("Content-Disposition"); got != `attachment; filename="arsip.zip"; filename*=UTF-8''arsip.zip` {
		t.Errorf("disposition = %q", got)
	}

	reader, contents := openZip(t, res.Body)

	want := []string{
		"satu.txt",
		"Proyek/",
		"Proyek/b.bin",
		"Proyek/Dalam/",
		"Proyek/Dalam/c.txt",
		"Proyek/FolderKosong/",
		"Proyek/kosong.txt",
		"lain.txt",
	}

	got := names(reader)
	slices.Sort(got)
	slices.Sort(want)

	if !slices.Equal(got, want) {
		t.Fatalf("entries = %v\nwant %v", got, want)
	}

	if !bytes.Equal(contents["satu.txt"], single) || !bytes.Equal(contents["Proyek/b.bin"], deep) {
		t.Fatal("file bytes differ")
	}

	if string(contents["Proyek/Dalam/c.txt"]) != "halo dunia" || string(contents["lain.txt"]) != "dari beta" || len(contents["Proyek/kosong.txt"]) != 0 {
		t.Fatal("small file bytes differ")
	}

	for _, file := range reader.File {
		if file.Name == "satu.txt" && file.Modified.Unix() != 1_700_000_000 {
			t.Errorf("modified = %v", file.Modified)
		}
	}
}

func TestZipDuplicateNamesGetSuffix(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	beta := f.add(t, "h-beta", "Beta")

	first := alpha.AddFile("", "laporan.pdf", []byte("satu"), 0)
	second := alpha.AddFile("", "laporan.pdf", []byte("dua"), 0)
	third := beta.AddFile("", "Laporan.PDF", []byte("tiga"), 0)
	folderA := alpha.AddFolder("", "Dok")
	folderB := beta.AddFolder("", "Dok")
	alpha.AddFile(folderA, "x.txt", []byte("a"), 0)
	beta.AddFile(folderB, "x.txt", []byte("b"), 0)

	res := f.client.PostJSON("/api/files/zip", body(
		node{"h-alpha", first}, node{"h-alpha", second}, node{"h-beta", third}, node{"h-alpha", folderA}, node{"h-beta", folderB},
	)).AssertOK()

	_, contents := openZip(t, res.Body)

	want := map[string]string{
		"laporan.pdf":     "satu",
		"laporan (2).pdf": "dua",
		"Laporan (3).PDF": "tiga",
		"Dok/x.txt":       "a",
		"Dok (2)/x.txt":   "b",
	}

	for name, value := range want {
		if string(contents[name]) != value {
			t.Errorf("%s = %q, want %q (have %v)", name, contents[name], value, keys(contents))
		}
	}
}

func keys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}

	slices.Sort(out)

	return out
}

func TestZipSanitisesHostileNames(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")

	a := alpha.AddFile("", "../../etc/passwd", []byte("1"), 0)
	b := alpha.AddFile("", "/absolut.txt", []byte("2"), 0)
	c := alpha.AddFile("", `..\windows\x.txt`, []byte("3"), 0)
	d := alpha.AddFolder("", "..")
	alpha.AddFile(d, "..", []byte("4"), 0)

	res := f.client.PostJSON("/api/files/zip", body(node{"h-alpha", a}, node{"h-alpha", b}, node{"h-alpha", c}, node{"h-alpha", d})).AssertOK()

	reader, _ := openZip(t, res.Body)

	for _, file := range reader.File {
		if file.Name == "" || file.Name[0] == '/' || slices.Contains(splitPath(file.Name), "..") || bytes.ContainsAny([]byte(file.Name), "\\") {
			t.Errorf("unsafe entry name %q", file.Name)
		}
	}

	if len(reader.File) != 5 {
		t.Fatalf("entries = %v", names(reader))
	}
}

func splitPath(name string) []string {
	return strings.Split(name, "/")
}

func TestZipValidation(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	alpha.AddFile("", "a.txt", []byte("a"), 0)

	f.client.PostJSON("/api/files/zip", map[string]any{"items": []any{}}).AssertUnprocessable().AssertJSON(map[string]string{"message": "Pilih minimal satu item"})
	f.client.PostJSON("/api/files/zip", body(node{"h-alpha", "tidak-ada"})).AssertNotFound()
	f.client.PostJSON("/api/files/zip", body(node{"tidak-ada", "x"})).AssertNotFound()
	f.client.PostJSON("/api/files/zip", body(node{"", ""})).AssertUnprocessable()
	f.client.PostBody("/api/files/zip", "application/json", []byte("{")).AssertStatus(400)
}

func TestZipSameItemTwiceIsIncludedOnce(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	a := alpha.AddFile("", "a.txt", []byte("a"), 0)

	res := f.client.PostJSON("/api/files/zip", body(node{"h-alpha", a}, node{"h-alpha", a})).AssertOK()

	reader, _ := openZip(t, res.Body)
	if len(reader.File) != 1 {
		t.Fatalf("entries = %v", names(reader))
	}
}

func TestZipTrashedFolderChildrenAreListed(t *testing.T) {
	f := newFleet(t)
	alpha := f.add(t, "h-alpha", "Alpha")
	folder := alpha.AddFolder("", "Sampah Saya")
	alpha.AddFile(folder, "z.txt", []byte("z"), 0)

	res := f.client.PostJSON("/api/files/zip", body(node{"h-alpha", folder})).AssertOK()

	reader, _ := openZip(t, res.Body)
	if !slices.Contains(names(reader), "Sampah Saya/z.txt") {
		t.Fatalf("entries = %v", names(reader))
	}
}
