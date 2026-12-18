-- Ejemplo de script Lua ejecutado con:
--   nrm lua examples/nrm_demo.lua
-- O desde nrm.toml:
--   [tasks.check]
--   runtime = "lua"
--   cmd = "examples/nrm_demo.lua"

local nrm = require("nrm")

nrm.log("Nova Runtime Manager v" .. nrm.version)
nrm.log("Proyecto: " .. nrm.root)
nrm.log("NODE_ENV: " .. nrm.env("NODE_ENV", "no definido"))

local toml, err = nrm.read(nrm.root .. "/nrm.toml")
if toml then
  nrm.log("nrm.toml detectado (" .. tostring(#toml) .. " bytes)")
else
  nrm.warn("No se encontró nrm.toml: " .. tostring(err))
end

local ok, code = nrm.exec("echo 'Hola desde nrm + Lua!'")
if not ok then
  os.exit(code or 1)
end
