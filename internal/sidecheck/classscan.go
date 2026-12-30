package sidecheck

import (
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// 一个 jar 里最多读多少个 class、单个和合计多大（读不完的按已读的算）。
const (
	maxClassFilesPerJar = 10000
	maxSingleClassBytes = 4 << 20
	maxTotalClassBytes  = 128 << 20
)

// scanJarSignals 收集一个 jar 的证据：data/ 下的服务端数据、class 里的注册和网络、客户端类引用和有没有加保护、
// mixin 配置里公共段打的是不是客户端类、Fabric 入口、jar 里套的 jar。
func scanJarSignals(idx jarFileIndex, meta ModMetadata) ScanSignals {
	var sig ScanSignals

	// 1. Scan resource/data directory entries.
	dataDirs := map[string]struct{}{}
	for _, f := range idx.list {
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			continue
		}
		norm := strings.TrimPrefix(f.Name, "/")
		lower := strings.ToLower(norm)
		if strings.HasPrefix(lower, "assets/") {
			sig.AssetFileCount++
			continue
		}
		if strings.HasPrefix(lower, "data/") {
			parts := strings.Split(norm, "/")
			if len(parts) < 3 {
				continue
			}
			base := strings.ToLower(parts[len(parts)-1])
			if base == "" || base == ".ds_store" || base == "thumbs.db" || base == "desktop.ini" {
				continue
			}
			ns := parts[1]
			sub := strings.ToLower(parts[2])
			if ns == "" || sub == "" || sub == "lang" {
				continue
			}
			sig.DataFileCount++
			sig.OuterDataFileCount++
			if sub != "tags" && sub != "tag" {
				sig.OuterNonTagDataFileCount++
				sig.HasNonTagServerData = true
			}
			key := "data/" + ns + "/" + parts[2]
			if (sub == "forge" || sub == "neoforge") && len(parts) >= 4 {
				key += "/" + parts[3]
			}
			dataDirs[key] = struct{}{}
		}
	}
	for k := range dataDirs {
		sig.ServerDataDirs = append(sig.ServerDataDirs, k)
	}
	sort.Strings(sig.ServerDataDirs)

	// Merge nested Jar-in-Jar server data / gameplay indicators.
	gameplaySet := map[string]struct{}{}
	for _, nj := range meta.NestedJars {
		if nj.HasServerData {
			sig.ServerDataDirs = appendUnique(sig.ServerDataDirs, "jarjar:"+nj.Path+":data")
		}
		if nj.HasNonTagServerData {
			sig.HasNonTagServerData = true
		}
		if nj.HasGameplayRegs {
			gameplaySet["jarjar:"+nj.Path+":gameplay"] = struct{}{}
		}
	}

	// 2. Scan .class files safely within bounded memory/file budgets.
	parsedClasses := map[string]ParsedClass{}
	legacyBases := map[string]struct{}{} // 同一父类只要有一个普通子类，就保留它的证据
	var legacyClientUse bool
	var totalClassBytes int64
	clientRefClasses := map[string]struct{}{}
	unguardedClient := map[string]struct{}{}
	isolatedClient := map[string]struct{}{}

	if meta.Loader == "coremod" {
		sig.HasCoremod = true
	}
	if _, ok := idx.files["META-INF/coremods.json"]; ok {
		sig.HasCoremod = true
	}

	for _, f := range idx.list {
		if f.FileInfo().IsDir() || !strings.HasSuffix(f.Name, ".class") {
			continue
		}
		if sig.ClassCount >= maxClassFilesPerJar || totalClassBytes >= maxTotalClassBytes {
			break
		}
		b, err := readEntry(f, maxSingleClassBytes)
		if err != nil {
			continue
		}
		totalClassBytes += int64(len(b))
		sig.ClassCount++

		pc, err := ParseClass(b)
		if err != nil {
			continue
		}
		if pc.JavaMajor > sig.MaxClassJavaMajor {
			sig.MaxClassJavaMajor = pc.JavaMajor
		}
		className := pc.ThisClass
		if className == "" {
			className = strings.TrimSuffix(f.Name, ".class")
		}
		if pc.legacyModID != "" {
			if sig.legacyModID == "" {
				sig.legacyModID = pc.legacyModID
			}
			// Forge 跳过的入口也不应计入客户端引用占比，否则会误禁用同包的通用模组。
			if pc.legacyClientSideOnly {
				continue
			}
			// 其余入口逐个加载，只要一个被 @SideOnly(CLIENT) 剔除，专用服务端就无法加载这个 jar。
			if pc.sideOnlyClient {
				sig.legacyClientEntry = true
				sig.HasClientEntrypointOnly = true
			}
		}
		parsedClasses[className] = pc

		isClientMixin := pc.HasMixinAnnotation && isDeclaredClientMixin(className, meta)
		isClientStripped := pc.clientOnlyClass() || pc.EventBusSubscriberClient

		// Detect gameplay / server registrations and networking (skip client-only mixin classes
		// and @OnlyIn(Dist.CLIENT)/@Environment(CLIENT) classes stripped on dedicated servers).
		if !isClientMixin && !isClientStripped {
			for _, g := range detectGameplaySignals(pc) {
				gameplaySet[g] = struct{}{}
			}
			if base, ok := legacyVisualSupers[pc.SuperClass]; ok && !pc.HasMixinAnnotation && !legacyClientHelper(pc) {
				legacyBases[base] = struct{}{}
			}
		}

		// Detect client-side class references & isolation status.
		hasClientRef, hasHardClientRef := inspectClientClassRefs(pc)
		if hasClientRef {
			sig.ClientClassCount++
			clientRefClasses[className] = struct{}{}
		}

		if isClientStripped {
			isolatedClient[className] = struct{}{}
		} else if hasHardClientRef {
			clientCall, clientField := legacyEntryClientRefs(pc)
			legacyClientUse = legacyClientUse || clientCall || clientField
			if clientCall || clientField || isHighRiskUnguardedClientClass(className, pc, meta) {
				unguardedClient[className] = struct{}{}
				// 字段声明不能证明入口会调用客户端，只用于判断风险和筛选辅助类。
				if pc.ModAnnotationID != "" || clientCall {
					sig.HasUnguardedModClientRef = true
				}
			} else {
				isolatedClient[className] = struct{}{}
			}
		}

		if !isClientMixin && !isClientStripped && hasServerSignal(pc) {
			sig.ServerClassCount++
		}
	}

	// 2b. Propagate intra-JAR @OnlyIn(Dist.CLIENT) / @Environment(CLIENT) references:
	// loading a stripped client class from an unguarded @Mod or common class throws RuntimeDistCleaner error on DEDICATED_SERVER.
	strippedClientClasses := map[string]struct{}{}
	for clsName, pc := range parsedClasses {
		// 旧版常由代理类或成员注解隔离客户端代码，单凭常量池引用不能向其他类传播风险。
		if pc.OnlyInClient || pc.EnvironmentClient {
			strippedClientClasses[clsName] = struct{}{}
		}
	}
	if len(strippedClientClasses) > 0 {
		for clsName, pc := range parsedClasses {
			if pc.clientOnlyClass() || pc.EventBusSubscriberClient {
				continue
			}
			refsStripped := false
			for _, cr := range pc.ClassRefs {
				if cr != clsName {
					if _, ok := strippedClientClasses[cr]; ok {
						refsStripped = true
						break
					}
				}
			}
			if !refsStripped {
				continue
			}
			if _, already := clientRefClasses[clsName]; !already {
				sig.ClientClassCount++
				clientRefClasses[clsName] = struct{}{}
			}
			if isHighRiskUnguardedClientClass(clsName, pc, meta) {
				unguardedClient[clsName] = struct{}{}
				if pc.ModAnnotationID != "" {
					sig.HasUnguardedModClientRef = true
				}
			} else {
				isolatedClient[clsName] = struct{}{}
			}
		}
	}

	// 多代 Forge 共用这些父类，均需排除界面占位容器和特效实体。
	// 旧版入口未隔离客户端引用时，普通包里的父类也只能作弱证据。独立的注册仍然生效。
	if !legacyClientUse {
		for base := range legacyBases {
			gameplaySet["extends:"+base] = struct{}{}
		}
	}

	// 3. Deep Mixin analysis: cross-reference *.mixins.json entries with parsed .class @Mixin targets.
	commonMixinTargets := map[string]struct{}{}
	hasAnyMixinConfig := len(meta.MixinConfigs) > 0
	hasClientMixin := false
	hasServerMixin := false
	hasNonClientCommonMixin := false

	for _, cfg := range meta.MixinConfigs {
		pkgSlash := strings.ReplaceAll(cfg.Package, ".", "/")
		resolveMixinClass := func(entry string) string {
			e := strings.ReplaceAll(strings.TrimSpace(entry), ".", "/")
			if pkgSlash != "" && e != "" {
				return pkgSlash + "/" + e
			}
			return e
		}

		if strings.EqualFold(cfg.Env, "client") {
			if len(cfg.Client) > 0 || len(cfg.Common) > 0 {
				hasClientMixin = true
			}
			continue
		}
		if len(cfg.Client) > 0 {
			hasClientMixin = true
		}
		if len(cfg.Server) > 0 {
			hasServerMixin = true
		}

		// Inspect common ("mixins") and server ("server") arrays for client-only target leaks.
		checkEntries := func(section string, entries []string) {
			for _, entry := range entries {
				clsName := resolveMixinClass(entry)
				pc, ok := parsedClasses[clsName]
				targetsClient := false
				if ok {
					for _, tgt := range pc.MixinTargets {
						if isClientOnlyPackage(tgt) {
							targetsClient = true
							key := cfg.Path + " [" + section + "] " + entry + " -> " + tgt
							commonMixinTargets[key] = struct{}{}
							unguardedClient[clsName] = struct{}{}
						}
					}
					if !targetsClient && !pc.clientOnlyClass() {
						_, hardClient := inspectClientClassRefs(pc)
						if hardClient && !hasDistGuard(pc) {
							targetsClient = true
							key := cfg.Path + " [" + section + "] " + entry + " -> client-ref"
							commonMixinTargets[key] = struct{}{}
							unguardedClient[clsName] = struct{}{}
						}
					}
				} else if looksLikeClientMixinName(entry) {
					targetsClient = true
					key := cfg.Path + " [" + section + "] " + entry
					commonMixinTargets[key] = struct{}{}
				}

				if section == "mixins" && !targetsClient {
					hasNonClientCommonMixin = true
				}
			}
		}

		checkEntries("mixins", cfg.Common)
		checkEntries("server", cfg.Server)
	}

	if hasAnyMixinConfig && (hasClientMixin || len(commonMixinTargets) > 0) && !hasServerMixin && !hasNonClientCommonMixin {
		sig.HasOnlyClientMixins = true
	}

	// 4. Inspect Fabric/Quilt entrypoints.
	if len(meta.Entrypoints) > 0 {
		hasMain := hasCommonEntrypoint(meta)
		hasServer := len(meta.Entrypoints["server"]) > 0
		hasClient := len(meta.Entrypoints["client"]) > 0
		if hasServer {
			sig.HasServerEntrypoint = true
		}
		if hasClient && !hasMain && !hasServer {
			sig.HasClientEntrypointOnly = true
		}
	}

	// 5. Propagate client-only signals from nested wrapper/core jars (e.g. mod.jar / META-INF/core/*.jar)
	// when the outer jar is a multi-loader/version wrapper with no server/gameplay content.
	if len(meta.NestedJars) > 0 && len(gameplaySet) == 0 && sig.OuterDataFileCount == 0 {
		nestedHasClientOnly := false
		nestedHasServer := false
		for _, nj := range meta.NestedJars {
			if nj.HasServerEntrypoint || nj.HasGameplayRegs || nj.HasNonTagServerData {
				nestedHasServer = true
				break
			}
			lowerPath := strings.ToLower(nj.Path)
			isCoreOrModJar := lowerPath == "mod.jar" || strings.HasPrefix(lowerPath, "meta-inf/core/")
			if isCoreOrModJar {
				if nj.HasClientEntrypointOnly || nj.HasOnlyClientMixins {
					nestedHasClientOnly = true
				}
				if len(nj.CommonMixinClientTargets) > 0 && nj.ClientClassCount*2 >= nj.ClassCount && nj.ClassCount > 0 {
					nestedHasClientOnly = true
					for _, t := range nj.CommonMixinClientTargets {
						commonMixinTargets[nj.Path+": "+t] = struct{}{}
					}
				}
			}
		}
		if nestedHasClientOnly && !nestedHasServer {
			if !sig.HasServerEntrypoint {
				sig.HasClientEntrypointOnly = true
			}
			if !hasServerMixin && !hasNonClientCommonMixin {
				sig.HasOnlyClientMixins = true
			}
		}
	}

	for g := range gameplaySet {
		sig.GameplayRegs = append(sig.GameplayRegs, g)
	}
	sort.Strings(sig.GameplayRegs)

	for c := range clientRefClasses {
		sig.ClientClassRefs = append(sig.ClientClassRefs, c)
	}
	sort.Strings(sig.ClientClassRefs)

	for c := range unguardedClient {
		sig.UnguardedClientRefs = append(sig.UnguardedClientRefs, c)
	}
	sort.Strings(sig.UnguardedClientRefs)

	for c := range isolatedClient {
		sig.IsolatedClientRefs = append(sig.IsolatedClientRefs, c)
	}
	sort.Strings(sig.IsolatedClientRefs)

	for t := range commonMixinTargets {
		sig.CommonMixinClientTargets = append(sig.CommonMixinClientTargets, t)
	}
	sort.Strings(sig.CommonMixinClientTargets)

	return sig
}

// 旧版 Forge 的 @SideOnly(CLIENT) 类也会在专用服务端被剔除。
// 仅方法或字段上的注解不影响所属类登记的物品和方块。
func (pc *ParsedClass) clientOnlyClass() bool {
	return pc.sideOnlyClient || pc.OnlyInClient || pc.EnvironmentClient
}

func detectGameplaySignals(pc ParsedClass) []string {
	var out []string
	add := func(label string) {
		out = appendUnique(out, label)
	}

	// Superclass / interface extensions of gameplay primitives.
	// Skip @Mixin classes: mixins often extend Block/Item/Entity solely to match target hierarchy.
	if !pc.HasMixinAnnotation {
		if name, ok := gameplaySupers[pc.SuperClass]; ok {
			add("extends:" + name)
		} else if name, ok := legacyGameplaySupers[pc.SuperClass]; ok {
			add("extends:" + name)
		}
		for _, iface := range pc.Interfaces {
			switch iface {
			case "net/minecraft/item/crafting/IRecipe", "net/minecraft/world/item/crafting/Recipe",
				"net/minecraft/world/item/crafting/RecipeSerializer",
				"net/minecraft/world/item/crafting/RecipeType",
				"net/minecraft/commands/CommandSource":
				add("implements:" + filepath.Base(iface))
			}
		}
	}

	// Constant pool class/member references to registries, networking, commands, and server hooks.
	checkRef := func(ref string) {
		switch {
		case strings.HasPrefix(ref, "net/minecraftforge/registries/DeferredRegister"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/registries/DeferredRegister"),
			strings.HasPrefix(ref, "dev/architectury/registry/registries/DeferredRegister"),
			strings.HasPrefix(ref, "net/blay09/mods/balm/api/block/BalmBlocks"),
			strings.HasPrefix(ref, "net/blay09/mods/balm/api/item/BalmItems"),
			strings.HasPrefix(ref, "fuzs/puzzleslib/api/init/"),
			strings.HasPrefix(ref, "com/teamresourceful/resourcefullib/common/registry/"),
			strings.HasPrefix(ref, "net/mehvahdjukaar/moonlight/api/platform/RegHelper"):
			if !pc.HasMixinAnnotation {
				add("DeferredRegister")
			}
		case ref == "net/minecraftforge/event/RegistryEvent$Register",
			strings.HasPrefix(ref, "net/minecraftforge/registries/RegisterEvent"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/registries/RegisterEvent"):
			if !pc.HasMixinAnnotation {
				add("Forge/NeoForgeRegistries")
			}
		case strings.HasPrefix(ref, "net/minecraft/core/registries/BuiltInRegistries"):
			// Only count if actually registering or referencing Registry.register; reading BuiltInRegistries can happen on client too.
			// Fabric 发布包里的 BuiltInRegistries 是 class_7923，同样光读不算，登记的调用由下面统一认（isRegistryRegister）。
			for _, mr := range pc.MemberRefs {
				if isRegistryRegister(mr) {
					add("Registry.register")
					break
				}
			}
		case strings.HasPrefix(ref, "net/minecraftforge/network/simple/SimpleChannel"),
			strings.HasPrefix(ref, "net/minecraftforge/network/NetworkRegistry"),
			strings.HasPrefix(ref, "net/minecraftforge/network/ChannelBuilder"):
			add("SimpleChannel/NetworkRegistry")
		case strings.HasPrefix(ref, "net/neoforged/neoforge/network/registration/PayloadRegistrar"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/network/event/RegisterPayloadHandlersEvent"),
			strings.HasPrefix(ref, "net/fabricmc/fabric/api/networking/v1/ServerPlayNetworking"),
			strings.HasPrefix(ref, "net/fabricmc/fabric/api/networking/v1/PayloadTypeRegistry"),
			strings.HasPrefix(ref, "dev/architectury/networking/NetworkManager"),
			strings.HasPrefix(ref, "net/blay09/mods/balm/api/network/"),
			strings.HasPrefix(ref, "fuzs/puzzleslib/api/network/"),
			strings.HasPrefix(ref, "com/teamresourceful/resourcefullib/common/networking/"),
			strings.HasPrefix(ref, "net/mehvahdjukaar/moonlight/api/platform/network/"),
			strings.HasPrefix(ref, "dev/xkmc/l2serial/network/"),
			strings.HasPrefix(ref, "net/minecraft/network/protocol/common/custom/CustomPacketPayload"):
			add("NetworkPayload/Channel")
		case strings.HasPrefix(ref, "com/mojang/brigadier/CommandDispatcher"),
			strings.HasPrefix(ref, "net/minecraft/commands/Commands"):
			// CommandDispatcher alone can appear in client commands (RegisterClientCommandsEvent);
			// count only when paired with server command registration or server classes.
			for _, cr := range pc.ClassRefs {
				if strings.Contains(cr, "RegisterCommandsEvent") ||
					strings.Contains(cr, "CommandRegistrationCallback") ||
					strings.Contains(cr, "MinecraftServer") ||
					strings.Contains(cr, "ServerPlayer") {
					add("Commands")
					break
				}
			}
		case strings.HasPrefix(ref, "net/minecraftforge/event/RegisterCommandsEvent"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/event/RegisterCommandsEvent"),
			strings.HasPrefix(ref, "net/fabricmc/fabric/api/command/v2/CommandRegistrationCallback"):
			add("Commands")
		case strings.HasPrefix(ref, "net/fabricmc/fabric/api/event/lifecycle/v1/ServerLifecycleEvents"),
			strings.HasPrefix(ref, "net/fabricmc/fabric/api/event/lifecycle/v1/ServerTickEvents"),
			strings.HasPrefix(ref, "net/minecraftforge/event/server/ServerAboutToStartEvent"),
			strings.HasPrefix(ref, "net/minecraftforge/event/server/ServerStartedEvent"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/event/server/ServerAboutToStartEvent"),
			strings.HasPrefix(ref, "net/neoforged/neoforge/event/server/ServerStartedEvent"),
			strings.HasPrefix(ref, "net/minecraft/server/dedicated/"):
			add("ServerLifecycle/Level")
		case ref == "net/minecraft/world/item/crafting/RecipeSerializer",
			ref == "net/minecraft/world/item/CreativeModeTab":
			// Count when used with registration/builder patterns.
			for _, cr := range pc.ClassRefs {
				if strings.Contains(cr, "Register") || strings.Contains(cr, "Registry") {
					add(filepath.Base(ref))
					break
				}
			}
		}
	}

	for _, cr := range pc.ClassRefs {
		checkRef(cr)
	}
	for _, mr := range pc.MemberRefs {
		if isRegistryRegister(mr) {
			add("Registry.register")
		}
		if !pc.HasMixinAnnotation && isForgeRegistration(mr) {
			add("Forge/NeoForgeRegistries")
		}
		if !pc.HasMixinAnnotation && (pc.legacyModID != "" || len(pc.legacyHandlers) > 0) {
			add(legacyDamageRule(&pc, mr))
		}
	}
	for _, tgt := range pc.MixinTargets {
		if strings.HasPrefix(tgt, "net/minecraft/server/") ||
			tgt == "net/minecraft/world/entity/ai/goal/GoalSelector" ||
			tgt == "net/minecraft/server/level/ChunkMap" {
			add("ServerMixin:" + filepath.Base(tgt))
		}
	}
	return out
}

// 旧版模组也可能只修改伤害结算。入口以外的类要有对应事件的通用监听方法，
// 仅订阅其他事件、读取伤害数值，或在客户端专用的方法里处理事件都不算。
func legacyDamageRule(pc *ParsedClass, ref string) string {
	const living = "net/minecraftforge/event/entity/living/"
	event, ok := strings.CutPrefix(ref, living)
	if !ok {
		return ""
	}
	switch event {
	case "LivingAttackEvent.setCanceled", "LivingHurtEvent.setCanceled", "LivingHurtEvent.setAmount",
		"LivingDamageEvent.setCanceled", "LivingDamageEvent.setAmount":
		name, _, _ := strings.Cut(event, ".")
		if pc.legacyModID != "" && !pc.MemberClientAnnotated || slices.Contains(pc.legacyHandlers, "(L"+living+name+";)V") {
			return name
		}
	}
	return ""
}

// 单凭常量池里的贴图或配置类型无法确定风险。字段可以逐个核对注解，
// 客户端调用无法从常量池定位到具体方法，有客户端专用成员时不据此禁用。
func legacyEntryClientRefs(pc ParsedClass) (call, field bool) {
	if pc.legacyModID == "" || pc.HasMixinAnnotation || hasDistGuard(pc) {
		return false, false
	}
	call = !pc.MemberClientAnnotated &&
		(slices.Contains(pc.MemberRefs, "net/minecraft/client/Minecraft.getMinecraft") ||
			slices.Contains(pc.MemberRefs, "net/minecraft/client/Minecraft.func_71410_x"))
	return call, pc.clientField
}

// 客户端界面也会继承 Container 作占位，特效也会继承 Entity。
func legacyClientHelper(pc ParsedClass) bool {
	// 仅按包名分段判断。ContainerEnderItemStorage 也含有 render 字样。
	if isClientOnlyPackage(pc.ThisClass) || strings.Contains(pc.ThisClass, "/gui/") {
		return true
	}
	return slices.Contains(pc.ClassRefs, "net/minecraft/client/Minecraft") && !pc.MemberClientAnnotated && !hasDistGuard(pc)
}

// Modrinth、CurseForge 上正式发布的 Fabric 模组（Loom remapJar 构建），class 里原版的类和方法是 Intermediary 名。
// 名字照 Yarn 1.20.1 的映射核对过（class_2378 是 Registry，class_7923 是 BuiltInRegistries），method_10230 和
// class_7923、class_2248、class_1792、class_1747 在一个真实的多加载器模组 jar 里也对上了；没核对过的不加。
var (
	// 往注册表里登记：Registry.register 的四个重载，和 Yarn 叫 registerReference 的两个
	intermediaryRegister = map[string]bool{
		"net/minecraft/class_2378.method_10226": true,
		"net/minecraft/class_2378.method_10230": true,
		"net/minecraft/class_2378.method_10231": true,
		"net/minecraft/class_2378.method_39197": true,
		"net/minecraft/class_2378.method_47984": true,
		"net/minecraft/class_2378.method_47985": true,
	}
	legacyVisualSupers = map[string]string{
		"net/minecraft/entity/Entity":           "Entity",
		"net/minecraft/entity/EntityLiving":     "EntityLiving",
		"net/minecraft/entity/EntityLivingBase": "EntityLivingBase",
		"net/minecraft/inventory/Container":     "Container",
	}
	// 老版方块和物品常直接引用客户端贴图类。旧版父类只用于识别游戏内容，
	// 不据此认定它们会在专用服务端加载这些客户端类。
	legacyGameplaySupers = map[string]string{
		"net/minecraft/block/Block":                      "Block",
		"net/minecraft/block/BlockContainer":             "BlockContainer",
		"net/minecraft/item/Item":                        "Item",
		"net/minecraft/item/ItemBlock":                   "ItemBlock",
		"net/minecraft/tileentity/TileEntity":            "TileEntity",
		"net/minecraft/potion/Potion":                    "Potion",
		"net/minecraft/enchantment/Enchantment":          "Enchantment",
		"net/minecraft/world/gen/feature/WorldGenerator": "WorldGenerator",
		"net/minecraft/entity/ai/EntityAIBase":           "EntityAIBase",
	}
	// 方块、物品、实体这些玩法类的父类 → 写进理由给人看的名字。Mojang 名（Forge、NeoForge 的模组）和 Fabric 的
	// Intermediary 名（只有方块、物品这四个）都在这一份里：认「注册了游戏内容」（detectGameplaySignals）和认「直接引用了
	// 客户端类的玩法类，标高风险」（isCommonGameplayClass）用的是同一份，原来后者只认 Mojang 名（2026-12-06 Carbon 复核 R4-2）
	gameplaySupers = map[string]string{
		"net/minecraft/world/level/block/Block":               "Block",
		"net/minecraft/world/level/block/BaseEntityBlock":     "BaseEntityBlock",
		"net/minecraft/world/item/Item":                       "Item",
		"net/minecraft/world/item/BlockItem":                  "BlockItem",
		"net/minecraft/world/entity/Entity":                   "Entity",
		"net/minecraft/world/entity/LivingEntity":             "LivingEntity",
		"net/minecraft/world/entity/Mob":                      "Mob",
		"net/minecraft/world/level/block/entity/BlockEntity":  "BlockEntity",
		"net/minecraft/world/inventory/AbstractContainerMenu": "AbstractContainerMenu",
		"net/minecraft/world/effect/MobEffect":                "MobEffect",
		"net/minecraft/world/item/enchantment/Enchantment":    "Enchantment",
		"net/minecraft/world/level/levelgen/feature/Feature":  "Feature",
		"net/minecraft/world/entity/ai/goal/Goal":             "Goal",
		"net/minecraft/class_2248":                            "Block",
		"net/minecraft/class_2237":                            "BaseEntityBlock",
		"net/minecraft/class_1792":                            "Item",
		"net/minecraft/class_1747":                            "BlockItem",
	}
)

// 1.7.10 使用 cpw.mods.fml，后续版本迁到 net.minecraftforge.fml。
// 注册事件的接收方可以直接调用 IForgeRegistry.register，不一定引用 ForgeRegistries。
// 客户端模组也会查询注册表，只有实际登记内容的方法才算，不能只看类名。
func isForgeRegistration(mr string) bool {
	owner, method, _ := strings.Cut(mr, ".")
	switch owner {
	case "cpw/mods/fml/common/registry/GameRegistry", "net/minecraftforge/fml/common/registry/GameRegistry":
		switch method {
		case "register", "registerWithItem", "registerBlock", "registerItem", "registerTileEntity",
			"registerTileEntityWithAlternatives", "registerWorldGenerator", "registerFuelHandler",
			"addRecipe", "addShapedRecipe", "addShapelessRecipe", "addSmelting":
			return true
		}
	case "cpw/mods/fml/common/registry/EntityRegistry", "net/minecraftforge/fml/common/registry/EntityRegistry":
		return method == "registerModEntity" || method == "registerGlobalEntityID" || method == "addSpawn"
	case "net/minecraftforge/fml/common/registry/IForgeRegistry", "net/minecraftforge/fml/common/registry/FMLControlledNamespacedRegistry",
		"net/minecraftforge/registries/IForgeRegistry", "net/minecraftforge/registries/ForgeRegistry":
		return method == "register" || method == "registerAll"
	}
	return false
}

// isRegistryRegister 常量池里的这个方法引用（「类.方法」）是不是往原版注册表里登记：Mojang 名、原来就认的 m_20352_、
// Fabric 的 Intermediary 名。
func isRegistryRegister(mr string) bool {
	return strings.HasPrefix(mr, "net/minecraft/core/Registry.register") ||
		strings.HasPrefix(mr, "net/minecraft/core/Registry.m_20352_") || intermediaryRegister[mr]
}

func hasServerSignal(pc ParsedClass) bool {
	if pc.HasMixinAnnotation {
		for _, tgt := range pc.MixinTargets {
			if strings.HasPrefix(tgt, "net/minecraft/server/") {
				return true
			}
		}
	}
	for _, cr := range pc.ClassRefs {
		if strings.HasPrefix(cr, "net/minecraft/server/dedicated/") ||
			strings.HasPrefix(cr, "net/fabricmc/fabric/api/event/lifecycle/v1/ServerLifecycleEvents") ||
			strings.HasPrefix(cr, "net/minecraftforge/event/server/ServerAboutToStartEvent") ||
			strings.HasPrefix(cr, "net/minecraftforge/event/server/ServerStartedEvent") ||
			strings.HasPrefix(cr, "net/neoforged/neoforge/event/server/ServerAboutToStartEvent") ||
			strings.HasPrefix(cr, "net/neoforged/neoforge/event/server/ServerStartedEvent") {
			return true
		}
	}
	return false
}

func inspectClientClassRefs(pc ParsedClass) (hasClientRef bool, hasHardClientRef bool) {
	check := func(s string) {
		// 旧版 Forge 通用包包含这个事件类。注册器声明事件参数不等于引用了渲染实现。
		if pc.EventBusSubscriberCommon && strings.TrimSuffix(s, ";") == "net/minecraftforge/client/event/ModelRegistryEvent" {
			hasClientRef = true
			return
		}
		if IsHardClientPackage(s) {
			hasClientRef = true
			hasHardClientRef = true
			return
		}
		if isClientOnlyPackage(s) {
			hasClientRef = true
		}
	}
	for _, cr := range pc.ClassRefs {
		check(cr)
	}
	for _, ur := range pc.Utf8Refs {
		// Utf8 descriptors like Lnet/minecraft/client/Minecraft;
		trimmed := strings.TrimPrefix(ur, "L")
		check(trimmed)
	}
	return hasClientRef, hasHardClientRef
}

// IsHardClientPackage 判断 JVM 内部类名是否属于已知的客户端包，供转换和运行时诊断共用。
func IsHardClientPackage(internalName string) bool {
	return strings.HasPrefix(internalName, "net/minecraft/client/") ||
		strings.HasPrefix(internalName, "com/mojang/blaze3d/") ||
		strings.HasPrefix(internalName, "org/lwjgl/") ||
		strings.HasPrefix(internalName, "net/minecraftforge/client/") ||
		strings.HasPrefix(internalName, "net/neoforged/neoforge/client/") ||
		strings.HasPrefix(internalName, "net/fabricmc/fabric/api/client/")
}

func isClientOnlyPackage(internalName string) bool {
	if IsHardClientPackage(internalName) {
		return true
	}
	if strings.Contains(internalName, "/client/") {
		return true
	}
	return strings.HasPrefix(internalName, "me/jellysquid/mods/sodium/client/") ||
		strings.HasPrefix(internalName, "net/caffeinemc/mods/sodium/client/") ||
		strings.HasPrefix(internalName, "org/embeddedt/embeddium/") ||
		strings.HasPrefix(internalName, "net/irisshaders/iris/") ||
		strings.HasPrefix(internalName, "net/coderbot/iris/") ||
		strings.HasPrefix(internalName, "mezz/jei/api/gui/") ||
		strings.HasPrefix(internalName, "mezz/jei/api/registration/") ||
		strings.HasPrefix(internalName, "mezz/jei/api/runtime/") ||
		strings.HasPrefix(internalName, "com/refinedmods/refinedstorage/screen/") ||
		strings.HasPrefix(internalName, "xaero/common/gui/") ||
		strings.HasPrefix(internalName, "xaero/map/gui/")
}

func isHighRiskUnguardedClientClass(className string, pc ParsedClass, meta ModMetadata) bool {
	if pc.clientOnlyClass() || pc.EventBusSubscriberClient || pc.MemberClientAnnotated || pc.HasJeiPlugin {
		return false
	}
	if hasDistGuard(pc) {
		return false
	}
	if isDataGenClass(className, pc) || isClientExtensionsClass(className, pc) {
		return false
	}
	if pc.HasMixinAnnotation {
		// Common or server mixin referencing hard client classes is high risk; client mixins are safe.
		return !isDeclaredClientMixin(className, meta)
	}
	// Trigger SidednessRisk only on high-risk common entrypoints/subscribers/gameplay classes:
	// 1. @Mod or Fabric main/server entrypoint
	if pc.ModAnnotationID != "" || isFabricMainOrServerEntrypoint(className, meta) {
		return true
	}
	// 2. Non-Dist.CLIENT @EventBusSubscriber
	if pc.EventBusSubscriberCommon {
		return true
	}
	// 3. Direct common gameplay class (excluding anonymous *$* client extension holders and client-named helpers)
	if isCommonGameplayClass(pc) && !strings.Contains(className, "$") && !isClientNamedHelper(className) {
		return true
	}
	return false
}

func isDataGenClass(className string, pc ParsedClass) bool {
	lower := strings.ToLower(className)
	if strings.Contains(lower, "/datagen/") || strings.Contains(lower, "/data/") {
		return true
	}
	checkProvider := func(name string) bool {
		if name == "" {
			return false
		}
		for _, suffix := range []string{
			"BlockStateProvider",
			"ItemModelProvider",
			"ModelProvider",
			"LanguageProvider",
			"SpriteSourceProvider",
			"DataProvider",
			"TagsProvider",
			"RecipeProvider",
			"LootTableProvider",
			"AdvancementProvider",
			"SoundDefinitionsProvider",
			"ParticleDescriptionProvider",
		} {
			if strings.HasSuffix(name, suffix) {
				return true
			}
		}
		return false
	}
	if checkProvider(pc.SuperClass) {
		return true
	}
	for _, ifc := range pc.Interfaces {
		if checkProvider(ifc) {
			return true
		}
	}
	return false
}

func isClientExtensionsClass(className string, pc ParsedClass) bool {
	isExt := func(name string) bool {
		return strings.HasSuffix(name, "IClientItemExtensions") ||
			strings.HasSuffix(name, "IClientFluidTypeExtensions") ||
			strings.HasSuffix(name, "IClientBlockExtensions") ||
			strings.HasSuffix(name, "IClientMobEffectExtensions")
	}
	for _, ifc := range pc.Interfaces {
		if isExt(ifc) {
			return true
		}
	}
	if strings.Contains(className, "$") {
		for _, cr := range pc.ClassRefs {
			if isExt(cr) {
				return true
			}
		}
	}
	return false
}

func isClientNamedHelper(className string) bool {
	lower := strings.ToLower(className)
	for _, seg := range []string{
		"/client/", "/gui/", "/screen/", "/screens/", "/render/", "/renderer/",
		"/renderers/", "/hud/", "/jei/", "/emi/", "/rei/", "/compat/", "/tooltip/",
		"/particle/", "/particles/", "/model/", "/models/", "/overlay/", "/keybind/", "/toast/",
	} {
		if strings.Contains(lower, seg) {
			return true
		}
	}
	base := lower
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	outer := base
	if j := strings.IndexByte(outer, '$'); j >= 0 {
		outer = outer[:j]
	}
	for _, kw := range []string{
		"client", "proxy", "screen", "renderer", "render", "model",
		"particle", "overlay", "keybind", "keymappings", "toast", "tooltip",
		"gui", "hud",
	} {
		if strings.Contains(outer, kw) {
			return true
		}
	}
	return false
}

// hasCommonEntrypoint 有没有两端都会跑的入口：Fabric 的 main、Quilt 的 init。
func hasCommonEntrypoint(meta ModMetadata) bool {
	return len(meta.Entrypoints["main"]) > 0 || len(meta.Entrypoints["init"]) > 0
}

func isFabricMainOrServerEntrypoint(className string, meta ModMetadata) bool {
	for _, key := range []string{"main", "init", "server"} {
		for _, ep := range meta.Entrypoints[key] {
			if i := strings.Index(ep, "::"); i >= 0 {
				ep = ep[:i]
			}
			norm := strings.ReplaceAll(strings.TrimSpace(ep), ".", "/")
			if norm != "" && norm == className {
				return true
			}
		}
	}
	return false
}

func isCommonGameplayClass(pc ParsedClass) bool {
	if pc.HasMixinAnnotation {
		return false
	}
	if _, ok := gameplaySupers[pc.SuperClass]; ok {
		return true
	}
	for _, iface := range pc.Interfaces {
		switch iface {
		case "net/minecraft/world/item/crafting/Recipe",
			"net/minecraft/world/item/crafting/RecipeSerializer",
			"net/minecraft/world/item/crafting/RecipeType":
			return true
		}
	}
	return false
}

func hasDistGuard(pc ParsedClass) bool {
	if pc.legacySidedProxy {
		return true
	}
	for _, cr := range pc.ClassRefs {
		if strings.Contains(cr, "DistExecutor") ||
			strings.Contains(cr, "FMLEnvironment") ||
			strings.Contains(cr, "FMLLoader") ||
			strings.Contains(cr, "api/distmarker/Dist") ||
			strings.Contains(cr, "fabricmc/api/EnvType") ||
			strings.Contains(cr, "FabricLoader") ||
			strings.Contains(cr, "SidedProxy") ||
			strings.Contains(cr, "DistHelper") ||
			strings.Contains(cr, "EnvExecutor") {
			return true
		}
	}
	for _, mr := range pc.MemberRefs {
		switch mr {
		case "cpw/mods/fml/relauncher/Side.CLIENT", "cpw/mods/fml/relauncher/Side.SERVER",
			"net/minecraftforge/fml/relauncher/Side.CLIENT", "net/minecraftforge/fml/relauncher/Side.SERVER":
			return true
		}
		if mr == "net/minecraft/world/World.isRemote" || mr == "net/minecraft/world/World.field_72995_K" ||
			strings.Contains(mr, "isClientSide") || strings.Contains(mr, "m_5776_") || strings.Contains(mr, "isClient") {
			return true
		}
	}
	return false
}

func isDeclaredClientMixin(className string, meta ModMetadata) bool {
	for _, cfg := range meta.MixinConfigs {
		pkgSlash := strings.ReplaceAll(cfg.Package, ".", "/")
		matches := func(entry string) bool {
			e := strings.ReplaceAll(strings.TrimSpace(entry), ".", "/")
			if pkgSlash != "" {
				return pkgSlash+"/"+e == className
			}
			return e == className
		}
		if strings.EqualFold(cfg.Env, "client") {
			for _, e := range cfg.Client {
				if matches(e) {
					return true
				}
			}
			for _, e := range cfg.Common {
				if matches(e) {
					return true
				}
			}
		}
		for _, e := range cfg.Client {
			if matches(e) {
				return true
			}
		}
	}
	return false
}

func looksLikeClientMixinName(entry string) bool {
	lower := strings.ToLower(entry)
	return strings.HasPrefix(lower, "client.") ||
		strings.Contains(lower, "minecraftclient") ||
		strings.Contains(lower, "gamerenderer") ||
		strings.Contains(lower, "worldrenderer") ||
		strings.Contains(lower, "levelrenderer") ||
		strings.Contains(lower, "guimixin") ||
		strings.Contains(lower, "screenmixin") ||
		strings.Contains(lower, "soundengine")
}
