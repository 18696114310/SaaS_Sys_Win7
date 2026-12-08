package api

import (
	"net/http"
	"os"
	"strings"

	"saas_sys_win7/internal/config"
)

// shopInfo 读取门店信息：优先数据库 settings，其次启动时从 shop-id.txt 读到的值。
func (s *Server) shopInfo() map[string]interface{} {
	get := func(key, fallback string) string {
		if v, err := s.store.GetSetting(key); err == nil {
			if v = strings.TrimSpace(v); v != "" {
				return v
			}
		}
		return fallback
	}
	return map[string]interface{}{
		"shop_name": get("shop_name", ""),
		"shop_id":   get("shop_id", s.cfg.ShopID),
		"address":   get("shop_address", ""),
		"phone":     get("shop_phone", ""),
	}
}

// handleShop 读取或修改门店信息。
// 门店标识改动后同步写回 shop-id.txt，避免文件与界面长期不一致——运维脚本和
// 老版本升级都还认这个文件，两边以数据库为准、文件跟随。
func (s *Server) handleShop(w http.ResponseWriter, r *http.Request, u *User) {
	switch r.Method {
	case http.MethodGet:
		if !s.require(w, u, "system.read") {
			return
		}
		writeOK(w, s.shopInfo())

	case http.MethodPost:
		if !s.require(w, u, "system.write") {
			return
		}
		var body map[string]interface{}
		if !readJSON(w, r, &body) {
			return
		}
		name := strings.TrimSpace(getString(body, "shop_name"))
		shopID := strings.TrimSpace(getString(body, "shop_id"))
		address := strings.TrimSpace(getString(body, "address"))
		phone := strings.TrimSpace(getString(body, "phone"))
		if len([]rune(name)) > 40 {
			writeError(w, http.StatusBadRequest, "门店名称不能超过 40 个字")
			return
		}
		if len(shopID) > 64 {
			writeError(w, http.StatusBadRequest, "门店标识不能超过 64 个字符")
			return
		}
		if len([]rune(address)) > 120 {
			writeError(w, http.StatusBadRequest, "地址不能超过 120 个字")
			return
		}
		if len(phone) > 32 {
			writeError(w, http.StatusBadRequest, "联系电话不能超过 32 个字符")
			return
		}

		pairs := [][2]string{
			{"shop_name", name},
			{"shop_id", shopID},
			{"shop_address", address},
			{"shop_phone", phone},
		}
		for _, p := range pairs {
			if err := s.store.SetSetting(p[0], p[1]); err != nil {
				writeError(w, http.StatusInternalServerError, "保存失败: "+err.Error())
				return
			}
		}
		if shopID != "" {
			_ = os.WriteFile(config.ShopIDPath(s.cfg.DataDir), []byte(shopID), 0644)
		}
		s.audit(u, "update_shop", "shop", 0, name+"/"+shopID)
		writeOK(w, s.shopInfo())

	default:
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
	}
}
