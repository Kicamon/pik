#!/usr/bin/env bash
set -euo pipefail

# 定位脚本所在的项目根目录
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC_BIN="${ROOT_DIR}/bin/pik"

# 如果尚未构建 bin/pik，则先构建
if [[ ! -x "${SRC_BIN}" ]]; then
    echo "未找到 ${SRC_BIN}，正在构建..."
    (cd "${ROOT_DIR}" && go build -trimpath -o bin/pik ./cmd/pik)
fi

INSTALL_DIR="${HOME}/.local/share/pik"
BIN_DIR="${INSTALL_DIR}/bin"
LINK_DIR="${HOME}/.local/bin"
LINK_PATH="${LINK_DIR}/pik"

# 复制 pik 到 ~/.local/share/pik/bin/pik
mkdir -p "${BIN_DIR}"
install -m 0755 "${SRC_BIN}" "${BIN_DIR}/pik"
echo "已安装: ${BIN_DIR}/pik"

# 在 ~/.local/bin 中创建指向 ~/.local/share/pik/bin/pik 的软链接
mkdir -p "${LINK_DIR}"
ln -sfn "${BIN_DIR}/pik" "${LINK_PATH}"
echo "已创建软链接: ${LINK_PATH} -> ${BIN_DIR}/pik"

# 提示 PATH 配置
case ":${PATH}:" in
    *":${LINK_DIR}:"*)
        ;;
    *)
        echo "提示: ${LINK_DIR} 不在 PATH 中，请将以下内容加入 shell 配置文件:"
        echo "  export PATH=\"\${HOME}/.local/bin:\${PATH}\""
        ;;
esac
