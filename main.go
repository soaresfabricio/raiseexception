package main

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	_ "image/png"
	"log"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// Screen and timing match the original GameMaker room config.
const (
	screenW = 1024
	screenH = 768
	tps     = 30
)

// Physics constants tuned to match GameMaker's Box2D world
// (gravity=10, pixelsToMeters=0.1, character density=0.5, friction=0.2).
const (
	gravity   = 0.5
	jumpForce = -11.0
	moveSpeed = 4.0
	maxFall   = 15.0
	friction  = 0.75
)

// Sprites are embedded so the binary is self-contained.
//
//go:embed RaiseException.gmx/sprites/images/sprite0_0.png
var charPNG []byte

//go:embed RaiseException.gmx/sprites/images/sprite1_0.png
var platPNG []byte

//go:embed RaiseException.gmx/sprites/images/Main_idle_0.png
var idle0PNG []byte

//go:embed RaiseException.gmx/sprites/images/Main_idle_1.png
var idle1PNG []byte

//go:embed RaiseException.gmx/sprites/images/Main_idle_2.png
var idle2PNG []byte

//go:embed RaiseException.gmx/sprites/images/Main_idle_3.png
var idle3PNG []byte

func mustLoadImage(data []byte) *ebiten.Image {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		panic(err)
	}
	return ebiten.NewImageFromImage(img)
}

// ---------- Axis-aligned bounding box ----------

type rect struct{ l, r, t, b float64 }

func (a rect) overlapsX(b rect) bool { return a.l < b.r && a.r > b.l }

// ---------- Platform ----------

// sprite1 metadata from sprite1.sprite.gmx
const (
	p1OrigX = 160.0
	p1OrigY = 160.0
	// Collision bbox (the solid top surface of the tile graphic)
	p1BboxL = 0.0
	p1BboxR = 304.0
	p1BboxT = 178.0
	p1BboxB = 319.0
)

type platform struct {
	drawX, drawY float64
	drawScale    float64
	coll         rect
	img          *ebiten.Image
}

func newPlatform(img *ebiten.Image, x, y, scale float64) platform {
	return platform{
		img:       img,
		drawX:     x - p1OrigX*scale,
		drawY:     y - p1OrigY*scale,
		drawScale: scale,
		coll: rect{
			l: x + (p1BboxL-p1OrigX)*scale,
			r: x + (p1BboxR-p1OrigX)*scale,
			t: y + (p1BboxT-p1OrigY)*scale,
			b: y + (p1BboxB-p1OrigY)*scale,
		},
	}
}

func (p *platform) draw(dst *ebiten.Image, camX float64) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(p.drawScale, p.drawScale)
	op.GeoM.Translate(p.drawX-camX, p.drawY)
	dst.DrawImage(p.img, op)
}

// ---------- Player ----------

// sprite0 metadata from sprite0.sprite.gmx
const (
	cW     = 32.0
	cH     = 70.0
	cOrigX = 16.0 // horizontal center
	cOrigY = 35.0 // vertical center
)

// Main_idle frames are 260×260; the visible character occupies bbox x:67-165 y:5-259.
// We align the frame so that character center (116, 132) maps to the player's world position.
const (
	idleCharCX = 116.0
	idleCharCY = 132.0
	// Scale idle frame to match sprite0 character size on screen.
	idleScaleX = cW / (165.0 - 67.0)  // 32/98 ≈ 0.33
	idleScaleY = cH / (259.0 - 5.0)   // 70/254 ≈ 0.28
)

type player struct {
	x, y       float64
	vx, vy     float64
	onGround   bool
	facingLeft bool

	runImg     *ebiten.Image
	idleFrames []*ebiten.Image
	animTick   int
	animFrame  int
}

func newPlayer(runImg *ebiten.Image, idleFrames []*ebiten.Image) player {
	return player{
		x:          192,
		y:          416,
		facingLeft: true, // original room spawns with scaleX = -1
		runImg:     runImg,
		idleFrames: idleFrames,
	}
}

// bounds returns the character's AABB in world space.
// sprite0 origin is at center, so bounds are symmetric around (x, y).
func (p *player) bounds() rect {
	return rect{
		l: p.x - cOrigX,
		r: p.x - cOrigX + cW,
		t: p.y - cOrigY,
		b: p.y - cOrigY + cH,
	}
}

func (p *player) update(platforms []platform) {
	left := ebiten.IsKeyPressed(ebiten.KeyArrowLeft) || ebiten.IsKeyPressed(ebiten.KeyA)
	right := ebiten.IsKeyPressed(ebiten.KeyArrowRight) || ebiten.IsKeyPressed(ebiten.KeyD)
	jump := inpututil.IsKeyJustPressed(ebiten.KeyArrowUp) ||
		inpututil.IsKeyJustPressed(ebiten.KeyW) ||
		inpututil.IsKeyJustPressed(ebiten.KeySpace)

	switch {
	case left:
		p.vx = -moveSpeed
		p.facingLeft = true
	case right:
		p.vx = moveSpeed
		p.facingLeft = false
	default:
		p.vx *= friction
		if math.Abs(p.vx) < 0.1 {
			p.vx = 0
		}
	}

	if jump && p.onGround {
		p.vy = jumpForce
		p.onGround = false
	}

	p.vy += gravity
	if p.vy > maxFall {
		p.vy = maxFall
	}

	// Horizontal movement with left-wall clamp.
	p.x += p.vx
	if p.x-cOrigX < 0 {
		p.x = cOrigX
		p.vx = 0
	}

	// Vertical movement then platform landing resolution.
	p.y += p.vy
	p.onGround = false
	b := p.bounds()
	for _, pl := range platforms {
		if !b.overlapsX(pl.coll) {
			continue
		}
		// Land only when descending through the platform's top surface.
		if p.vy >= 0 && b.b >= pl.coll.t && b.b-p.vy <= pl.coll.t {
			p.y = pl.coll.t - cH + cOrigY
			p.vy = 0
			p.onGround = true
			b = p.bounds()
		}
	}

	// Respawn if player falls out of the world.
	if p.y > screenH+200 {
		p.x, p.y = 192, 416
		p.vx, p.vy = 0, 0
	}

	// Advance idle animation at ~8 FPS (every 4 game ticks at 30 TPS).
	p.animTick++
	if p.animTick >= 4 {
		p.animTick = 0
		p.animFrame = (p.animFrame + 1) % len(p.idleFrames)
	}
}

func (p *player) draw(dst *ebiten.Image, camX float64) {
	idle := p.onGround && p.vx == 0
	if idle && len(p.idleFrames) > 0 {
		p.drawIdle(dst, camX)
	} else {
		p.drawRun(dst, camX)
	}
}

func (p *player) drawRun(dst *ebiten.Image, camX float64) {
	op := &ebiten.DrawImageOptions{}
	if p.facingLeft {
		op.GeoM.Scale(-1, 1)
		op.GeoM.Translate(cW, 0)
	}
	op.GeoM.Translate(p.x-cOrigX-camX, p.y-cOrigY)
	dst.DrawImage(p.runImg, op)
}

func (p *player) drawIdle(dst *ebiten.Image, camX float64) {
	frame := p.idleFrames[p.animFrame]
	op := &ebiten.DrawImageOptions{}
	// Scale the large idle frame down to character size, aligning
	// the character's visual center (idleCharCX, idleCharCY) with world (x, y).
	if p.facingLeft {
		op.GeoM.Scale(-idleScaleX, idleScaleY)
		op.GeoM.Translate(idleCharCX*idleScaleX, -idleCharCY*idleScaleY)
	} else {
		op.GeoM.Scale(idleScaleX, idleScaleY)
		op.GeoM.Translate(-idleCharCX*idleScaleX, -idleCharCY*idleScaleY)
	}
	op.GeoM.Translate(p.x-camX, p.y)
	dst.DrawImage(frame, op)
}

// ---------- Game ----------

// Platform positions from room0.room.gmx instance list.
var platformDefs = [][3]float64{
	{160, 608, 1.0},
	{480, 608, 1.0},
	{800, 608, 1.0},
	{1088, 608, 0.9},
}

type game struct {
	player    player
	platforms []platform
	camX      float64
}

func newGame() *game {
	charImg := mustLoadImage(charPNG)
	platImg := mustLoadImage(platPNG)
	idleFrames := []*ebiten.Image{
		mustLoadImage(idle0PNG),
		mustLoadImage(idle1PNG),
		mustLoadImage(idle2PNG),
		mustLoadImage(idle3PNG),
	}

	platforms := make([]platform, len(platformDefs))
	for i, d := range platformDefs {
		platforms[i] = newPlatform(platImg, d[0], d[1], d[2])
	}

	return &game{
		player:    newPlayer(charImg, idleFrames),
		platforms: platforms,
	}
}

func (g *game) Update() error {
	if ebiten.IsKeyPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}

	g.player.update(g.platforms)

	// Smooth camera that follows the player horizontally.
	target := g.player.x - screenW/2
	if target < 0 {
		target = 0
	}
	g.camX += (target - g.camX) * 0.12

	return nil
}

func (g *game) Draw(screen *ebiten.Image) {
	screen.Fill(color.RGBA{0xC0, 0xC0, 0xC0, 0xFF}) // #C0C0C0 matches room0 background

	for i := range g.platforms {
		g.platforms[i].draw(screen, g.camX)
	}
	g.player.draw(screen, g.camX)

	ebitenutil.DebugPrint(screen, "← → / A D: move  |  ↑ / W / Space: jump  |  Esc: quit")
}

func (g *game) Layout(_, _ int) (int, int) { return screenW, screenH }

func main() {
	ebiten.SetWindowSize(screenW, screenH)
	ebiten.SetWindowTitle("RaiseException")
	ebiten.SetTPS(tps)
	if err := ebiten.RunGame(newGame()); err != nil {
		log.Fatal(err)
	}
}
