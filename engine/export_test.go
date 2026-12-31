package engine

// NewToken is newToken, for tests.
func (g *Game) NewToken(def string, ctrl int) int { return g.newToken(def, ctrl, Battlefield) }
