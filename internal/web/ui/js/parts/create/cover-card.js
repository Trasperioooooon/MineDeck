// 向导与导入「配置服务器参数」顶部封面条部件：
// 核心色 30% 底 + 16px 淡棋盘格，左边 64×64 头像（默认核心像素图标，可点换图裁成 64×64 PNG），
// 中间就地编辑的服务器名称与简介，右下角「单击以修改服务器名称/简介」提示。

import { h, tr } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { setTip } from "../../kit/tip.js";
import { attachIconInput } from "./icon-crop.js";

const KNOWN_CORES = new Set(CORES);
const coreAttr = c => (KNOWN_CORES.has(c) ? c : "unknown");

/**
 * 创建顶部封面条。
 * opts: {
 *   core, name, motd, iconDataUrl,
 *   editableIcon?: boolean, showMotd?: boolean,
 *   hint?: string, namePlaceholder?: string, motdPlaceholder?: string,
 *   onName?(val), onMotd?(val), onIcon?(dataUrl)
 * }
 */
export function createCoverCard(opts = {}) {
  let core = opts.core || "paper";
  let iconDataUrl = opts.iconDataUrl || "";
  const editableIcon = opts.editableIcon !== false;
  const showMotd = opts.showMotd !== false;

  const savEl = h("span", { class: "s3-sav", "data-core": coreAttr(core) });
  const fileInp = editableIcon
    ? h("input", { type: "file", class: "k-sr", tabindex: "-1", "aria-label": tr("create.cover.chooseIcon", "选择服务器图标") })
    : null;
  const ovEl = editableIcon
    ? h("span", { class: "s3-avov", "aria-hidden": "true", html: icon("camera") })
    : null;
  const clearBtn = editableIcon
    ? h("button", {
        type: "button",
        class: "s3-avx",
        "aria-label": tr("create.cover.reset", "恢复默认图标"),
        "data-tip": tr("create.cover.resetTip", "恢复默认图标"),
        html: icon("x"),
        hidden: true,
        onclick: e => {
          e.stopPropagation();
          setIcon("");
          if (typeof opts.onIcon === "function") opts.onIcon("");
        },
      })
    : null;

  const avEl = editableIcon
    ? h("button", {
        type: "button",
        class: "s3-avbtn",
        "aria-label": tr("create.cover.change", "更换服务器图标"),
        "data-tip": tr("create.cover.changeTip", "更换服务器图标（自动居中裁剪为 64×64 PNG）"),
        onclick: () => fileInp.click(),
      }, savEl, ovEl, clearBtn)
    : h("div", {
        class: "s3-avbtn is-ro",
        "data-tip": opts.roIconTip || "沿用原有服务器图标",
      }, savEl);

  if (editableIcon && fileInp) {
    attachIconInput(fileInp, dataUrl => {
      setIcon(dataUrl);
      if (typeof opts.onIcon === "function") opts.onIcon(dataUrl);
    });
  }

  const nameErrEl = h("span", { class: "s3-name-err", role: "alert" });
  const nameInput = h("input", {
    type: "text",
    class: "s3-ie is-title",
    value: opts.name || "",
    placeholder: opts.namePlaceholder || tr("create.cover.namePlaceholder", "输入服务器名称"),
    "aria-label": tr("create.cover.name", "服务器名称"),
    autocomplete: "off",
    spellcheck: "false",
    maxlength: "40",
    oninput: () => {
      if (typeof opts.onName === "function") opts.onName(nameInput.value);
      if (nameInput.classList.contains("is-bad")) {
        const err = typeof opts.validateName === "function" ? opts.validateName(nameInput.value) : "";
        setNameBad(!!err, err);
      }
    },
    onblur: () => {
      if (typeof opts.validateName === "function") {
        const err = opts.validateName(nameInput.value);
        setNameBad(!!err, err);
      }
    },
  });

  const motdInput = showMotd
    ? h("input", {
        type: "text",
        class: "s3-ie is-sub",
        value: opts.motd ?? "",
        placeholder: opts.motdPlaceholder || tr("create.cover.motdPlaceholder", "输入服务器简介（显示在多人游戏列表）"),
        "aria-label": tr("create.cover.motd", "服务器简介"),
        autocomplete: "off",
        spellcheck: "false",
        maxlength: "120",
        oninput: () => {
          if (typeof opts.onMotd === "function") opts.onMotd(motdInput.value);
        },
      })
    : null;

  const nameRow = h("div", { class: "s3-name-row" }, nameInput, nameErrEl);
  const textCol = h("div", { class: "s3-idtext" }, nameRow, motdInput);

  const hintText = opts.hint ?? (showMotd ? tr("create.cover.edit", "单击以修改服务器名称/简介") : "单击以修改服务器名称");
  const hintBtn = hintText
    ? h("button", {
        type: "button",
        class: "s3-idhint",
        text: hintText,
        onclick: () => {
          nameInput.focus({ preventScroll: true });
          nameInput.select();
        },
      })
    : null;

  const root = h("div", {
    class: "s3-cov",
    "data-core": coreAttr(core),
  },
    h("div", { class: "s3-idrow" }, avEl, textCol, hintBtn),
    fileInp,
  );

  function paintAvatar() {
    const key = coreAttr(core);
    root.dataset.core = key;
    savEl.dataset.core = key;
    if (iconDataUrl) {
      savEl.classList.add("is-icon");
      savEl.replaceChildren(h("img", { src: iconDataUrl, alt: "" }));
    } else {
      savEl.classList.remove("is-icon");
      savEl.innerHTML = pixelSvg(key, 48);
    }
    if (clearBtn) clearBtn.hidden = !iconDataUrl;
  }

  function setIcon(dataUrl) {
    iconDataUrl = String(dataUrl || "");
    paintAvatar();
  }

  function setCore(nextCore) {
    core = nextCore || "unknown";
    paintAvatar();
  }

  function setNameBad(on, tip = "") {
    const bad = !!on;
    nameInput.classList.toggle("is-bad", bad);
    nameErrEl.textContent = bad && tip ? tip : "";
    if (hintBtn) hintBtn.hidden = bad && !!tip;
    if (bad && tip) setTip(nameInput, tip);
    else if (!bad) setTip(nameInput, "");
  }

  paintAvatar();

  return {
    el: root,
    nameInput,
    motdInput,
    fileInput: fileInp,
    getName: () => nameInput.value,
    setName(val) {
      nameInput.value = String(val ?? "");
      setNameBad(false);
    },
    getMotd: () => (motdInput ? motdInput.value : ""),
    setMotd(val) {
      if (motdInput) motdInput.value = String(val ?? "");
    },
    getIcon: () => iconDataUrl,
    setIcon,
    setCore,
    setNameBad,
    focusName() {
      nameInput.focus({ preventScroll: true });
      nameInput.select();
    },
  };
}
