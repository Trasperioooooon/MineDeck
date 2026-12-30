package sidecheck

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const classMagic = 0xCAFEBABE

// ParsedClass 一个 .class 文件里读出来的东西：类名、父类和接口、常量池里引用的类和成员、注解（@OnlyIn、@Mixin、@Mod 等）。
type ParsedClass struct {
	MajorVersion             uint16
	JavaMajor                int
	AccessFlags              uint16
	ThisClass                string
	SuperClass               string
	Interfaces               []string
	ClassRefs                []string // Internal JVM names from CONSTANT_Class entries (e.g. net/minecraft/client/Minecraft)
	MemberRefs               []string // Owner + "." + Name from Fieldref/Methodref/InterfaceMethodref
	Utf8Refs                 []string // Descriptor/class-like Utf8 strings
	ModAnnotationID          string
	legacyModID              string   // 旧版 Forge 的 @Mod 用 modid，不参与新版入口引用的推断
	legacyClientSideOnly     bool     // @Mod(clientSideOnly=true) 由 Forge 在专用服务端主动跳过
	legacySubscriber         bool     // 当前成员有旧版 Forge 的 @SubscribeEvent 注解
	legacyHandlers           []string // 非客户端专用的旧版事件监听方法的描述符
	legacySidedProxy         bool     // 字段上的 @SidedProxy，注解类型不一定出现在 CONSTANT_Class 中
	clientField              bool     // 未标为客户端专用的字段引用了客户端类型
	sideOnlyClient           bool
	OnlyInClient             bool
	EnvironmentClient        bool
	EventBusSubscriberClient bool
	EventBusSubscriberCommon bool
	MemberClientAnnotated    bool // 至少一个方法或字段只在客户端加载
	HasMixinAnnotation       bool
	MixinTargets             []string // Internal class names targeted by @Mixin
	HasJeiPlugin             bool
}

type cpEntry struct {
	tag    byte
	number uint32
	utf8   string
	idx1   uint16
	idx2   uint16
}

type classReader struct {
	b    []byte
	pos  int
	pool []cpEntry
}

func (r *classReader) utf8At(idx uint16) string {
	if idx > 0 && int(idx) < len(r.pool) && r.pool[idx].tag == 1 {
		return r.pool[idx].utf8
	}
	return ""
}

func (r *classReader) rem() int { return len(r.b) - r.pos }

func (r *classReader) u1() (byte, error) {
	if r.pos >= len(r.b) {
		return 0, errors.New("unexpected EOF reading u1")
	}
	v := r.b[r.pos]
	r.pos++
	return v, nil
}

func (r *classReader) u2() (uint16, error) {
	if r.pos+2 > len(r.b) {
		return 0, errors.New("unexpected EOF reading u2")
	}
	v := binary.BigEndian.Uint16(r.b[r.pos : r.pos+2])
	r.pos += 2
	return v, nil
}

func (r *classReader) u4() (uint32, error) {
	if r.pos+4 > len(r.b) {
		return 0, errors.New("unexpected EOF reading u4")
	}
	v := binary.BigEndian.Uint32(r.b[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *classReader) skip(n int) error {
	if n < 0 || r.pos+n > len(r.b) {
		return errors.New("unexpected EOF skipping bytes")
	}
	r.pos += n
	return nil
}

func (r *classReader) bytes(n int) ([]byte, error) {
	if n < 0 || r.pos+n > len(r.b) {
		return nil, errors.New("unexpected EOF reading bytes")
	}
	out := r.b[r.pos : r.pos+n]
	r.pos += n
	return out, nil
}

// ParseClass 解析 .class（纯 Go，不执行；常量池按声明的个数分配，读越界就报错，不会无限分配）。
func ParseClass(data []byte) (ParsedClass, error) {
	var pc ParsedClass
	r := classReader{b: data}
	magic, err := r.u4()
	if err != nil {
		return pc, err
	}
	if magic != classMagic {
		return pc, fmt.Errorf("invalid class magic: 0x%x", magic)
	}
	if _, err := r.u2(); err != nil { // minor_version
		return pc, err
	}
	major, err := r.u2()
	if err != nil {
		return pc, err
	}
	pc.MajorVersion = major
	if major >= 45 {
		pc.JavaMajor = int(major) - 44
	}

	cpCount, err := r.u2()
	if err != nil {
		return pc, err
	}
	if cpCount == 0 {
		return pc, errors.New("invalid constant pool count 0")
	}
	cp := make([]cpEntry, cpCount)
	for i := 1; i < int(cpCount); i++ {
		tag, err := r.u1()
		if err != nil {
			return pc, err
		}
		cp[i].tag = tag
		switch tag {
		case 1: // Utf8
			n, err := r.u2()
			if err != nil {
				return pc, err
			}
			raw, err := r.bytes(int(n))
			if err != nil {
				return pc, err
			}
			cp[i].utf8 = string(raw)
		case 3, 4: // Integer, Float
			if cp[i].number, err = r.u4(); err != nil {
				return pc, err
			}
		case 5, 6: // Long, Double (occupies two slots)
			if err := r.skip(8); err != nil {
				return pc, err
			}
			i++
		case 7, 8, 16, 19, 20: // Class, String, MethodType, Module, Package
			idx, err := r.u2()
			if err != nil {
				return pc, err
			}
			cp[i].idx1 = idx
		case 9, 10, 11, 12, 17, 18: // Fieldref, Methodref, InterfaceMethodref, NameAndType, Dynamic, InvokeDynamic
			idx1, err := r.u2()
			if err != nil {
				return pc, err
			}
			idx2, err := r.u2()
			if err != nil {
				return pc, err
			}
			cp[i].idx1 = idx1
			cp[i].idx2 = idx2
		case 15: // MethodHandle
			if _, err := r.u1(); err != nil {
				return pc, err
			}
			idx, err := r.u2()
			if err != nil {
				return pc, err
			}
			cp[i].idx1 = idx
		default:
			return pc, fmt.Errorf("unknown constant pool tag %d at index %d", tag, i)
		}
	}

	r.pool = cp
	utf8At := r.utf8At
	classNameAt := func(idx uint16) string {
		if int(idx) > 0 && int(idx) < len(cp) && cp[idx].tag == 7 {
			return utf8At(cp[idx].idx1)
		}
		return ""
	}

	seenClass := map[string]struct{}{}
	addClassRef := func(name string) {
		if name == "" || strings.HasPrefix(name, "[") {
			return
		}
		if _, ok := seenClass[name]; !ok {
			seenClass[name] = struct{}{}
			pc.ClassRefs = append(pc.ClassRefs, name)
		}
	}

	seenMember := map[string]struct{}{}
	for i := 1; i < len(cp); i++ {
		e := cp[i]
		switch e.tag {
		case 7: // Class
			addClassRef(utf8At(e.idx1))
		case 9, 10, 11: // Fieldref, Methodref, InterfaceMethodref
			owner := classNameAt(e.idx1)
			var memberName string
			if int(e.idx2) > 0 && int(e.idx2) < len(cp) && cp[e.idx2].tag == 12 {
				memberName = utf8At(cp[e.idx2].idx1)
			}
			if owner != "" && memberName != "" {
				key := owner + "." + memberName
				if _, ok := seenMember[key]; !ok {
					seenMember[key] = struct{}{}
					pc.MemberRefs = append(pc.MemberRefs, key)
				}
			}
		case 1: // Utf8
			if strings.ContainsRune(e.utf8, '/') {
				pc.Utf8Refs = append(pc.Utf8Refs, e.utf8)
			}
		}
	}

	if pc.AccessFlags, err = r.u2(); err != nil {
		return pc, err
	}
	thisIdx, err := r.u2()
	if err != nil {
		return pc, err
	}
	pc.ThisClass = classNameAt(thisIdx)

	superIdx, err := r.u2()
	if err != nil {
		return pc, err
	}
	pc.SuperClass = classNameAt(superIdx)

	ifCount, err := r.u2()
	if err != nil {
		return pc, err
	}
	for i := 0; i < int(ifCount); i++ {
		idx, err := r.u2()
		if err != nil {
			return pc, err
		}
		if name := classNameAt(idx); name != "" {
			pc.Interfaces = append(pc.Interfaces, name)
		}
	}

	// Parse field annotations (best-effort; stop gracefully if truncated).
	if err := parseMembers(&r, &pc); err != nil {
		return pc, nil
	}
	// Parse method annotations.
	if err := parseMembers(&r, &pc); err != nil {
		return pc, nil
	}
	// Parse class-level attributes (RuntimeVisibleAnnotations / RuntimeInvisibleAnnotations).
	_ = parseAttributes(&r, &pc, true)
	return pc, nil
}

func parseMembers(r *classReader, pc *ParsedClass) error {
	count, err := r.u2()
	if err != nil {
		return err
	}
	for i := 0; i < int(count); i++ {
		if err := r.skip(4); err != nil { // access_flags(2) + name_index(2)
			return err
		}
		descriptor, err := r.u2()
		if err != nil {
			return err
		}
		// 同类里可以同时有通用监听器和只在客户端加载的渲染方法。
		// 合并同一成员的可见、不可见注解后再判断，避免受注解顺序影响。
		var member ParsedClass
		if err := parseAttributes(r, &member, false); err != nil {
			return err
		}
		if member.legacySidedProxy {
			pc.legacySidedProxy = true
		}
		if member.MemberClientAnnotated {
			pc.MemberClientAnnotated = true
		} else if member.legacySubscriber {
			pc.legacyHandlers = append(pc.legacyHandlers, r.utf8At(descriptor))
		} else if typ, ok := strings.CutPrefix(r.utf8At(descriptor), "L"); ok && IsHardClientPackage(typ) {
			// 方法描述符以左括号开头，不会把参数和返回类型当作字段。
			pc.clientField = true
		}
	}
	return nil
}

func parseAttributes(r *classReader, pc *ParsedClass, isClass bool) error {
	attrCount, err := r.u2()
	if err != nil {
		return err
	}
	for i := 0; i < int(attrCount); i++ {
		nameIdx, err := r.u2()
		if err != nil {
			return err
		}
		attrLen, err := r.u4()
		if err != nil {
			return err
		}
		if int(attrLen) < 0 || int(attrLen) > r.rem() {
			return errors.New("attribute length out of bounds")
		}
		attrName := r.utf8At(nameIdx)
		if attrName == "RuntimeVisibleAnnotations" || attrName == "RuntimeInvisibleAnnotations" {
			raw, err := r.bytes(int(attrLen))
			if err != nil {
				return err
			}
			ar := classReader{b: raw, pool: r.pool}
			parseAnnotations(&ar, pc, isClass)
		} else {
			if err := r.skip(int(attrLen)); err != nil {
				return err
			}
		}
	}
	return nil
}

type parsedAnnotation struct {
	typeDesc string
	values   map[string][]string
}

func parseAnnotations(r *classReader, pc *ParsedClass, isClass bool) {
	n, err := r.u2()
	if err != nil {
		return
	}
	for i := 0; i < int(n); i++ {
		ann, err := readAnnotation(r, 0)
		if err != nil {
			return
		}
		applyAnnotation(pc, ann, isClass)
	}
}

func readAnnotation(r *classReader, depth int) (parsedAnnotation, error) {
	var ann parsedAnnotation
	if depth > 16 {
		return ann, errors.New("annotation recursion depth exceeded")
	}
	typeIdx, err := r.u2()
	if err != nil {
		return ann, err
	}
	ann.typeDesc = r.utf8At(typeIdx)
	ann.values = map[string][]string{}
	numPairs, err := r.u2()
	if err != nil {
		return ann, err
	}
	for i := 0; i < int(numPairs); i++ {
		nameIdx, err := r.u2()
		if err != nil {
			return ann, err
		}
		key := r.utf8At(nameIdx)
		vals, err := readElementValue(r, depth+1)
		if err != nil {
			return ann, err
		}
		if key != "" && len(vals) > 0 {
			ann.values[key] = append(ann.values[key], vals...)
		}
	}
	return ann, nil
}

func readElementValue(r *classReader, depth int) ([]string, error) {
	if depth > 16 {
		return nil, errors.New("element value recursion depth exceeded")
	}
	tag, err := r.u1()
	if err != nil {
		return nil, err
	}
	switch tag {
	case 'B', 'C', 'D', 'F', 'I', 'J', 'S', 'Z', 's':
		idx, err := r.u2()
		if err != nil {
			return nil, err
		}
		// 注解的布尔值用 CONSTANT_Integer 存储，显式的 false 与未声明等效。
		if tag == 'Z' && int(idx) < len(r.pool) && r.pool[idx].tag == 3 && r.pool[idx].number != 0 {
			return []string{"true"}, nil
		}
		if tag == 's' {
			if s := r.utf8At(idx); s != "" {
				return []string{s}, nil
			}
		}
		return nil, nil
	case 'e': // enum_const_value: type_name_index(u2) + const_name_index(u2)
		typeIdx, err := r.u2()
		if err != nil {
			return nil, err
		}
		constIdx, err := r.u2()
		if err != nil {
			return nil, err
		}
		t := r.utf8At(typeIdx)
		c := r.utf8At(constIdx)
		if t != "" || c != "" {
			return []string{t + "." + c}, nil
		}
		return nil, nil
	case 'c': // class_info_index(u2)
		idx, err := r.u2()
		if err != nil {
			return nil, err
		}
		if s := r.utf8At(idx); s != "" {
			return []string{s}, nil
		}
		return nil, nil
	case '@': // nested annotation
		_, err := readAnnotation(r, depth+1)
		return nil, err
	case '[': // array_value
		numValues, err := r.u2()
		if err != nil {
			return nil, err
		}
		var out []string
		for i := 0; i < int(numValues); i++ {
			vals, err := readElementValue(r, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, vals...)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown annotation element tag %q", tag)
	}
}

func applyAnnotation(pc *ParsedClass, ann parsedAnnotation, isClass bool) {
	switch ann.typeDesc {
	case "Lcpw/mods/fml/common/SidedProxy;", "Lnet/minecraftforge/fml/common/SidedProxy;":
		pc.legacySidedProxy = !isClass
	case "Lcpw/mods/fml/common/eventhandler/SubscribeEvent;", "Lnet/minecraftforge/fml/common/eventhandler/SubscribeEvent;":
		pc.legacySubscriber = !isClass
	case "Lnet/minecraftforge/fml/relauncher/SideOnly;", "Lcpw/mods/fml/relauncher/SideOnly;":
		side := strings.TrimSuffix(ann.typeDesc, "Only;") + ";.CLIENT"
		if slices.Contains(ann.values["value"], side) {
			if isClass {
				pc.sideOnlyClient = true
			} else {
				pc.MemberClientAnnotated = true
			}
		}
	case "Lnet/minecraftforge/api/distmarker/OnlyIn;", "Lnet/neoforged/api/distmarker/OnlyIn;":
		for _, v := range ann.values["value"] {
			if strings.HasSuffix(v, ".CLIENT") {
				if isClass {
					pc.OnlyInClient = true
				} else {
					pc.MemberClientAnnotated = true
				}
			}
		}
	case "Lnet/fabricmc/api/Environment;":
		for _, v := range ann.values["value"] {
			if strings.HasSuffix(v, ".CLIENT") {
				if isClass {
					pc.EnvironmentClient = true
				} else {
					pc.MemberClientAnnotated = true
				}
			}
		}
	case "Lnet/minecraftforge/fml/common/Mod$EventBusSubscriber;", "Lnet/neoforged/fml/common/Mod$EventBusSubscriber;", "Lnet/neoforged/fml/common/EventBusSubscriber;":
		if isClass {
			hasClient := false
			hasServer := false
			for _, v := range ann.values["value"] {
				if strings.HasSuffix(v, ".CLIENT") {
					hasClient = true
				}
				if strings.HasSuffix(v, ".DEDICATED_SERVER") || v == "Lnet/minecraftforge/fml/relauncher/Side;.SERVER" {
					hasServer = true
				}
			}
			if hasClient && !hasServer {
				pc.EventBusSubscriberClient = true
			} else {
				pc.EventBusSubscriberCommon = true
			}
		}
	case "Lcpw/mods/fml/common/Mod;", "Lnet/minecraftforge/fml/common/Mod;", "Lnet/neoforged/fml/common/Mod;":
		if isClass {
			if ids := ann.values["modid"]; len(ids) > 0 {
				pc.legacyModID = ids[0]
				pc.legacyClientSideOnly = slices.Contains(ann.values["clientSideOnly"], "true")
			}
			for _, v := range ann.values["value"] {
				if v != "" {
					pc.ModAnnotationID = v
					break
				}
			}
			hasClient := false
			hasServer := false
			for _, v := range ann.values["dist"] {
				if strings.HasSuffix(v, ".CLIENT") {
					hasClient = true
				}
				if strings.HasSuffix(v, ".DEDICATED_SERVER") {
					hasServer = true
				}
			}
			if hasClient && !hasServer {
				pc.OnlyInClient = true
			}
		}
	case "Lorg/spongepowered/asm/mixin/Mixin;":
		if isClass {
			pc.HasMixinAnnotation = true
			for _, v := range ann.values["value"] {
				if norm := descriptorToInternalName(v); norm != "" {
					pc.MixinTargets = appendUnique(pc.MixinTargets, norm)
				}
			}
			for _, v := range ann.values["targets"] {
				norm := strings.ReplaceAll(strings.TrimSpace(v), ".", "/")
				if norm != "" {
					pc.MixinTargets = appendUnique(pc.MixinTargets, norm)
				}
			}
		}
	case "Lmezz/jei/api/JeiPlugin;":
		if isClass {
			pc.HasJeiPlugin = true
		}
	}
}

func descriptorToInternalName(desc string) string {
	desc = strings.TrimSpace(desc)
	if strings.HasPrefix(desc, "L") && strings.HasSuffix(desc, ";") && len(desc) > 2 {
		return desc[1 : len(desc)-1]
	}
	return strings.ReplaceAll(desc, ".", "/")
}

func appendUnique(dst []string, s string) []string {
	if s == "" {
		return dst
	}
	for _, x := range dst {
		if x == s {
			return dst
		}
	}
	return append(dst, s)
}
