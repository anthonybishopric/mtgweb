package adventure

// Ground is the biome that the player stands in, or that the place they are in belongs to.
func (s *Save) Ground(w *World) int {
	if s.Inside != nil {
		if p := w.place(s.Inside.Place); p != nil {
			return p.Biome
		}
	}
	return max(0, w.Land(int(s.X)/Tile, int(s.Y)/Tile)-1)
}

// Letter is the color of the mana that the biome's lands make, as in costs.
func (b *Biome) Letter() string {
	for i, n := range [...]string{"white", "blue", "black", "red", "green"} {
		if b.Name == n {
			return "WUBRG"[i : i+1]
		}
	}
	return "C"
}
