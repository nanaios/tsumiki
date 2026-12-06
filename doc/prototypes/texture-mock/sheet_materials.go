package main

// materialRows builds the sample sheet of material presets.
func materialRows() []row {
	gray := autoRamp(hex("#84848c"))
	sand := autoRamp(hex("#cfb27a"))
	moss := autoRamp(hex("#5b8434"))

	c1 := cobbleDome(7, 3, 0.9, 1.2)
	c2 := cobbleDome(3, 3, 0.9, 1.2)
	c3 := cobbleDome(1, 3, 0.9, 1.2)
	cobble1 := c1.colorize(gray)
	mossy := c2.colorize(gray)
	recolor(mossy, c2, moss, func(x, y int) bool {
		n := vnoise(5, 5, float64(x)+0.5, float64(y)+0.5, 4, 4)
		return n+float64(y)/16*0.45 > 0.78
	})

	oak := autoRamp(hex("#a2723f"))
	dark := autoRamp(hex("#5e3f24"))
	light := autoRamp(hex("#c7a46c"))
	woodTop := autoRamp(hex("#b48a52"))
	barkR := autoRamp(hex("#5a4129"))
	barkSide := autoRamp(hex("#6a4c30"))

	logTop := logTopMap(3, 7.6, 7.4).colorize(woodTop)
	for y := 0; y < mw; y++ {
		for x := 0; x < mw; x++ {
			if x == 0 || y == 0 || x == mw-1 || y == mw-1 {
				logTop.SetNRGBA(x, y, barkR[1+int(2*rnd(3, x, y, 11))])
			}
		}
	}

	iron := autoRamp(hex("#b4b6bc"))
	steel := autoRamp(hex("#8d939c"))
	gold := autoRamp(hex("#e2b23a"))
	copper := autoRamp(hex("#c4703f"))
	patina := autoRamp(hex("#4fa088"))
	brushed := autoRamp(hex("#a9adb4"))

	cu := metalMap(4, metalOpts{panels: 2})
	copperImg := cu.colorize(copper)
	recolor(copperImg, cu, patina, func(x, y int) bool {
		if cu.at(x, y) == 0 && rnd(4, x, y, 12) < 0.75 {
			return true
		}
		return vnoise(4, 6, float64(x)+0.5, float64(y)+0.5, 4, 4) > 0.68
	})

	r := func(title string, ps []panel, ramps [][]px) row { return row{title: title, panels: ps, ramps: ramps} }
	return []row{
		r("1. 丸石風（色は1色選ぶだけ。下の5色は自動で作った段）", []panel{
			{cobble1, "灰色・模様 1", "石は9個、大きさに差を付ける"},
			{c2.colorize(gray), "灰色・模様 2", "seed を変えると別の並び"},
			{c3.colorize(sand), "砂岩の色", "色と seed を変えた"},
			{mossy, "模様 2 に苔を重ねる", "下ほど多く。明暗は石のまま"},
			{tile2(cobble1), "2×2 に並べる", "ブロックを並べても継ぎ目が出ない"},
		}, [][]px{gray, gray, sand, moss, gray}),
		r("2. 木材風", []panel{
			{planksMap(2, 4).colorize(oak), "板（横）", "継ぎ目、木目、上の縁の明るさ"},
			{planksMap(5, 4).colorize(dark), "板（濃い色）", "色と seed だけ変えた"},
			{planksMap(8, 4).transpose().colorize(light), "板（縦・角度 0°）", "向きは角度で"},
			{logTop, "丸太の断面", "年輪の中心＝起点"},
			{barkMap(6).colorize(barkSide), "丸太の側面", "樹皮の割れ目"},
		}, [][]px{oak, dark, light, woodTop, barkSide}),
		r("3. 金属風", []panel{
			{metalMap(1, metalOpts{panels: 1, rivets: true}).colorize(iron), "鉄板と鋲", "縁の明暗と四隅の鋲"},
			{metalMap(1, metalOpts{panels: 2}).colorize(steel), "4枚のパネル", "パネルの数を選ぶ"},
			{metalMap(1, metalOpts{panels: 1, sheen: true}).colorize(gold), "金・つやの帯", "つやの角度は 135°"},
			{copperImg, "銅＋緑青を重ねる", "継ぎ目から広がる"},
			{hairlineMap(11).colorize(brushed), "ヘアライン", "細く長い筋"},
		}, [][]px{iron, steel, gold, copper, brushed}),
	}
}

// materialRows2 builds the sheet of the additional presets.
func materialRows2() []row {
	brick, mortar := autoRamp(hex("#a5523a")), autoRamp(hex("#b9b3a7"))
	stoneB := autoRamp(hex("#8a8a90"))
	gray, brown := autoRamp(hex("#8a8783")), autoRamp(hex("#8f7a62"))
	dirt := autoRamp(hex("#7a5536"))
	sand := autoRamp(hex("#dbc78f"))
	grass := autoRamp(hex("#5f9a3a"))
	leaf := autoRamp(hex("#4f8a2e"))
	wool := autoRamp(hex("#dedad2"))
	stone := autoRamp(hex("#86868c"))
	ore := autoRamp(hex("#3db2d6"))
	ice := autoRamp(hex("#9cc8ee"))
	crystal := autoRamp(hex("#8f63e6"))
	obsidian := autoRamp(hex("#3d2b5c"))
	glass := autoRamp(hex("#bfe3ee"))
	glowY := autoRamp(hex("#e8b34a"))
	darkStone := autoRamp(hex("#4c4854"))
	glowT := autoRamp(hex("#3fd6c6"))

	r := func(title string, ps []panel, ramps [][]px) row { return row{title: title, panels: ps, ramps: ramps} }
	return []row{
		r("1. 石と土", []panel{
			{bricksImg(brick, mortar, 1), "レンガ", "目地は別の色の段"},
			{stoneBricksImg(stoneB, 2), "石レンガ（ひび）", "ひびは仕上げとして足す"},
			{gravelImg(gray, brown, 3), "砂利", "丸石と同じ手順で小さく、2系統の色"},
			{dirtMap(4).colorize(dirt), "土", "小さな塊を散らす"},
			{sandImg(sand, 5), "砂", "細かい粒。明暗の差は小さく"},
		}, [][]px{brick, stoneB, gray, dirt, sand}),
		r("2. 自然", []panel{
			{grassSideImg(dirt, grass, 6), "草の側面", "土の上に長さがばらばらの草"},
			{leavesImg(leaf, 7), "葉（透ける）", "すき間の一部は透明"},
			{woolImg(wool, 8), "羊毛", "明暗の差を小さく、細かい毛"},
			{oreImg(stone, ore, 9), "鉱石", "石の上に鉱石の粒を重ねる"},
			{iceImg(ice, 10), "氷", "斜めのつやとひび"},
		}, [][]px{grass, leaf, wool, ore, ice}),
		r("3. 魔法・特殊", []panel{
			{crystalImg(crystal, 11), "水晶", "面ごとの明暗、縁が光る"},
			{obsidianImg(obsidian, 12), "黒曜石風", "暗い地に明るい筋"},
			{glassImg(glass), "ガラス（透ける）", "枠とつやだけ、中は透明"},
			{glowstoneImg(glowY, 13), "光る石", "粒の中心ほど明るい"},
			{veinsImg(darkStone, glowT, 14), "光る筋の石", "暗い石に光るひび"},
		}, [][]px{crystal, obsidian, glass, glowY, glowT}),
	}
}
