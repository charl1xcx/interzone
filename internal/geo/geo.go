// Package geo places IP addresses on the Host screen's map of Iran, offline:
// Iranian addresses to a town, others to a country. The data is DB-IP Lite
// (https://db-ip.com, CC BY 4.0) and Natural Earth's borders, made by
// scripts/geo/build.py.
package geo

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
)

// Credit is the attribution DB-IP's license asks for.
const Credit = "IP locations by DB-IP.com"

// Shape is a country's border ring, lon/lat pairs.
type Shape struct {
	Country string
	Ring    [][2]float64
}

// Place is where an address is.
type Place struct {
	Country  string // ISO 3166 code
	Town     string // in Iran only
	Province string
	ISP      string // the network, in Iran only
	Lat, Lon float64
}

// Label is a named spot drawn on the map.
type Label struct {
	Name     string
	Lat, Lon float64
}

// Cities are the biggest, so the map reads at a glance.
var Cities = []Label{
	{"Tehran", 35.69, 51.39}, {"Mashhad", 36.30, 59.61}, {"Isfahan", 32.65, 51.67}, {"Karaj", 35.83, 50.99},
	{"Shiraz", 29.59, 52.58}, {"Tabriz", 38.08, 46.29}, {"Qom", 34.64, 50.88}, {"Ahvaz", 31.32, 48.67},
	{"Kermanshah", 34.31, 47.07}, {"Urmia", 37.55, 45.08}, {"Rasht", 37.28, 49.58}, {"Zahedan", 29.50, 60.86},
	{"Kerman", 30.28, 57.08}, {"Yazd", 31.90, 54.37}, {"Bandar Abbas", 27.18, 56.27}, {"Hamadan", 34.80, 48.51},
	{"Sari", 36.56, 53.06}, {"Bushehr", 28.97, 50.84}, {"Birjand", 32.87, 59.22}, {"Ardabil", 38.25, 48.29},
}

// Seas are the waters on the map.
var Seas = []Label{{"Caspian Sea", 39.4, 51.2}, {"Persian Gulf", 27.0, 51.6}, {"Gulf of Oman", 25.0, 58.6}}

//go:embed ip.bin
var raw []byte

type span struct {
	start, end uint64
	v          int
}

type table struct {
	places     []Place
	countries  []Place
	ir4, ir6   []span
	world      []span
	isps       []string
	isp4, isp6 []span
}

var (
	once sync.Once
	data *table
)

func load() *table {
	once.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			panic(err)
		}
		r := bufio.NewReader(zr)
		var magic [4]byte
		if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "IZG1" {
			panic("geo: bad ip.bin")
		}
		u := func() uint64 { n, _ := binary.ReadUvarint(r); return n }
		s := func() float64 { n, _ := binary.ReadVarint(r); return float64(n) / 100 }
		str := func() string {
			b := make([]byte, u())
			_, _ = io.ReadFull(r, b)
			return string(b)
		}
		t := &table{}
		for n := u(); n > 0; n-- {
			lat, lon := s(), s()
			town := str()
			t.places = append(t.places, Place{Country: "IR", Lat: lat, Lon: lon, Town: town, Province: str()})
		}
		for n := u(); n > 0; n-- {
			var cc [2]byte
			_, _ = io.ReadFull(r, cc[:])
			lat, lon := s(), s()
			t.countries = append(t.countries, Place{Country: string(cc[:]), Lat: lat, Lon: lon})
		}
		spans := func() []span {
			out := make([]span, u())
			last := ^uint64(0) // -1, so the first gap is the first start
			for i := range out {
				a := last + 1 + u()
				b := a + u()
				out[i], last = span{a, b, int(u())}, b
			}
			return out
		}
		t.ir4, t.ir6, t.world = spans(), spans(), spans()
		for n := u(); n > 0; n-- {
			t.isps = append(t.isps, str())
		}
		t.isp4, t.isp6 = spans(), spans()
		data = t
	})
	return data
}

func find(spans []span, ip uint64) (int, bool) {
	i := sort.Search(len(spans), func(i int) bool { return spans[i].end >= ip })
	if i < len(spans) && spans[i].start <= ip {
		return spans[i].v, true
	}
	return 0, false
}

// Locate says where an address is; false for private and unknown ones.
func Locate(a netip.Addr) (Place, bool) {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return Place{}, false
	}
	t := load()
	if a.Is4() {
		ip := uint64(binary.BigEndian.Uint32(a.AsSlice()))
		if i, ok := find(t.ir4, ip); ok {
			p := t.places[i]
			if j, ok := find(t.isp4, ip); ok {
				p.ISP = t.isps[j]
			}
			return p, true
		}
		if i, ok := find(t.world, ip); ok {
			return t.countries[i], true
		}
		return Place{}, false
	}
	b := a.As16()
	ip := binary.BigEndian.Uint64(b[:8])
	if i, ok := find(t.ir6, ip); ok {
		p := t.places[i]
		if j, ok := find(t.isp6, ip); ok {
			p.ISP = t.isps[j]
		}
		return p, true
	}
	return Place{}, false
}

// Find is Iran's towns and the world's countries matching q, those
// starting with it first, n at most. A country's Town is its name.
func Find(q string, n int) []Place {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	var starts, countries, has, inName []Place
	for _, p := range load().places {
		t := strings.ToLower(p.Town)
		switch {
		case strings.HasPrefix(t, q):
			starts = append(starts, p)
		case strings.Contains(t, q) || strings.Contains(strings.ToLower(p.Province), q):
			has = append(has, p)
		}
	}
	for _, p := range Countries() {
		switch t := strings.ToLower(p.Town); {
		case strings.HasPrefix(t, q) || strings.ToLower(p.Country) == q:
			countries = append(countries, p)
		case strings.Contains(t, q):
			inName = append(inName, p)
		}
	}
	out := slices.Concat(starts, countries, has, inName)
	return out[:min(n, len(out))]
}

// Countries are the countries addresses are placed in, but Iran, named,
// each at its middle.
func Countries() []Place {
	var out []Place
	seen := map[string]bool{}
	for _, p := range load().countries {
		if name := countryNames[p.Country]; name != "" && p.Country != "IR" && !seen[p.Country] {
			seen[p.Country] = true
			p.Town = name
			out = append(out, p)
		}
	}
	return out
}

// AllCountries are the countries as placed, unnamed: for scripts/geo/names.
func AllCountries() []Place { return slices.Clone(load().countries) }

// CountryName is a country's English name, its code if it has none.
func CountryName(code string) string {
	if n := countryNames[code]; n != "" {
		return n
	}
	return code
}
