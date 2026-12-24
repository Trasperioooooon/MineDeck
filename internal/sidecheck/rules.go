package sidecheck

import "strings"

func canonicalModID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	return strings.ReplaceAll(id, "-", "_")
}

func canonicalCompactID(id string) string {
	return strings.ReplaceAll(canonicalModID(id), "_", "")
}

// protectedDualSideIDs 双端都要的模组：服务端一律留着，别的证据再像客户端也不禁用（任务、背包、JEI 这类两端都装的）。
var protectedDualSideIDs = toCanonicalSet([]string{
	"ftbquests", "ftb_quests",
	"ftblibrary", "ftb_library",
	"ftbteams", "ftb_teams",
	"ftbxmodcompat", "ftb_xmod_compat",
	"ftbchunks", "ftb_chunks",
	"ftbessentials", "ftb_essentials",
	"ftbranks", "ftb_ranks",
	"ftbultimine", "ftb_ultimine",
	"itemfilters", "item_filters",
	"kubejs", "kubejs_create", "kubejsarsnouveau", "probejs",
	"rhino", "architectury",
	"jei", "emi", "rei", "roughlyenoughitems", "roughlyenoughresources",
	"jade", "wthit", "theoneprobe",
	"waystones", "yes_steve_model", "touhou_little_maid",
	"paxi", "globalpacks", "global_data_and_resourcepacks",
	"coroutil", "balm", "curios", "accessories", "accessories_compat_layer",
	"citadel", "geckolib", "azurelib", "terra_curio",
	"modernfix", "ferritecore", "spark",
	"puzzleslib", "moonlight", "supplementaries", "amendments",
	"create", "cloth_config", "cloth-config", "cloth_config_forge",
	"appleskin",
	"kotlinforforge", "kffmod", "fabric-api", "fabric_api", "qsl",
	"placebo", "bookshelf", "collective", "cupboard", "framework",
	"octolib", "resourcefullib", "resourcefulconfig",
	"supermartijn642corelib", "supermartijn642configlib",
	"terrablender", "glitchcore", "structure_gel", "valhelsia_core",
	"yungsapi", "zeta", "autoreglib", "patchouli", "caelus",
	"playeranimator", "smartbrainlib", "botarium", "polymer",
	"connectivity", "packetfixer", "fastboot",
	"cme_entitytracker", "cme_goalselector",
	"naturecompassxaero", "naturescompass", "explorerscompass",
	"xaerominimap", "xaeroworldmap",
	"athena", "jamlib", "epherolib", "connectorextras",
	"connector", "connectormod", "sinytra_connector", "forgified_fabric_api",
	"forgeconfigapiport",
})

// knownClientOnlyIDs 公认只在客户端用的模组（渲染优化、光影、小地图、界面、缩放这类）。jar 里带着非标签的服务端数据时不算。
var knownClientOnlyIDs = toCanonicalSet([]string{
	"oculus", "embeddium", "embeddium_extra", "embeddiumextra",
	"rubidium", "rubidium_extra", "textrues_embeddium_options",
	"sodium", "sodium-extra", "sodium_extra", "reeses-sodium-options", "reeses_sodium_options",
	"sodiumdynamiclights", "sodiumextras", "sodiumleafculling",
	"sodiumoptionsapi", "sodiumoptionsmodcompat",
	"iris", "nvidium", "acedium",
	"fancymenu", "drippyloadingscreen",
	"controlling", "mousetweaks", "customskinloader",
	"chat_heads", "entity_model_features", "entity_texture_features",
	"entityculling", "moreculling", "ambientsounds",
	"legendarytooltips", "betteradvancements", "torohealth", "toastcontrol",
	"configured", "catalogue", "modmenu",
	"notenoughanimations", "skinlayers3d", "waveycapes",
	"visuality", "fallingleaves", "immediatelyfast", "fpsreducer", "betterfpsdist",
	"euphoria_patcher", "irisflw", "oculus_flywheel_compat",
	"justzoom", "zoomify", "okzoomer",
	"badoptimizations", "farsight_view", "pickupnotifier", "xaeroplus",
	"clientcrafting", "cherishedworlds", "citresewn", "continuity",
	"vanillin", "wakes", "better_client", "audio_improvements",
	"betterbiomeblend", "bettergrassify", "bettermodsbutton", "biomemusic",
	"cutthrough", "deleteworldstotrash", "distraction_free_recipes",
	"fast-ip-ping", "fast_ip_ping", "gpumemleakfix", "hrtffix",
	"immersivearmorhud", "immersivelanterns", "immersivemessages", "immersivetips",
	"iris_shader_folder", "justenoughprofessions", "leavemybarsalone",
	"mc2_interactivefoliage", "miningspeedtooltips",
	"no-report-button", "no_report_button", "nondirectionaldamagetiltfix",
	"overflowingbars", "particleeffects", "particle_core",
	"resourcepackoverrides", "yungsmenutweaks", "certain_questing_additions",
	"itemborders", "advancementplaques", "equipmentcompare",
	"sdrp", "betterbiomereblend", "particle_effects",
	"lightspeed", "fastload", "dashloader", "imblocker", "ingameime",
	"minemenu",
})

// clientSupportLibraryIDs 给客户端界面用的库：本身不算服务端模组，有留下的模组依赖就留着，
// 只被客户端模组依赖的由依赖图剔掉。
var clientSupportLibraryIDs = toCanonicalSet([]string{
	"konkrete",
	"melody",
	"searchables",
	"yet_another_config_lib_v3",
	"yacl",
	"prism",
	"iceberg",
	"owo",
	"owo_lib",
	"pollen",
})

func toCanonicalSet(ids []string) map[string]struct{} {
	out := make(map[string]struct{}, len(ids)*2)
	for _, id := range ids {
		out[canonicalModID(id)] = struct{}{}
		out[canonicalCompactID(id)] = struct{}{}
	}
	return out
}

func matchesIDSet(set map[string]struct{}, meta ModMetadata) (string, bool) {
	candidates := make([]string, 0, 1+len(meta.Also))
	if meta.ID != "" {
		candidates = append(candidates, meta.ID)
	}
	candidates = append(candidates, meta.Also...)
	for _, c := range candidates {
		if _, ok := set[canonicalModID(c)]; ok {
			return c, true
		}
		if _, ok := set[canonicalCompactID(c)]; ok {
			return c, true
		}
	}
	return "", false
}

func isProtectedDualSide(meta ModMetadata) (string, bool) {
	return matchesIDSet(protectedDualSideIDs, meta)
}

func isKnownClientOnly(meta ModMetadata) (string, bool) {
	// 只看主模组 ID（没有 ID 时才看 Also）：双端的兼容模组可能在 jar 里套着客户端的桥接（如 ConnectorExtras 套着 modmenu 的桥），
	// 不能因为套着的那个 ID 在名单里就当成客户端模组。
	if meta.ID != "" {
		if _, ok := knownClientOnlyIDs[canonicalModID(meta.ID)]; ok {
			return meta.ID, true
		}
		if _, ok := knownClientOnlyIDs[canonicalCompactID(meta.ID)]; ok {
			return meta.ID, true
		}
		return "", false
	}
	return matchesIDSet(knownClientOnlyIDs, meta)
}

func isClientSupportLibrary(meta ModMetadata) (string, bool) {
	return matchesIDSet(clientSupportLibraryIDs, meta)
}

var builtinLoaderIDs = map[string]struct{}{
	"minecraft":             {},
	"forge":                 {},
	"neoforge":              {},
	"fml":                   {},
	"javafml":               {},
	"lowcodefml":            {},
	"fabric":                {},
	"fabricloader":          {},
	"fabric-loader":         {},
	"quilt_loader":          {},
	"quilt-loader":          {},
	"quilted_fabric_loader": {},
	"java":                  {},
	"mixinextras":           {},
	"modloader":             {},
}

// IsBuiltinLoaderID 判断整合包转换时可由加载器或运行环境直接提供的依赖。
func IsBuiltinLoaderID(id string) bool {
	_, ok := builtinLoaderIDs[strings.ToLower(strings.TrimSpace(id))]
	return ok
}
