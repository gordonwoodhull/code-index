--- A simple event emitter module.
-- Supports registering callbacks and emitting named events.

local M = {}

--- Create a new EventEmitter instance.
--- @param name string The emitter name for debug output.
--- @return table A new EventEmitter.
function M:new(name)
  local instance = {
    name = name,
    listeners = {},
  }
  setmetatable(instance, { __index = self })
  return instance
end

--- Register a callback for the given event name.
function M:on(event, callback)
  if not self.listeners[event] then
    self.listeners[event] = {}
  end
  table.insert(self.listeners[event], callback)
end

--- Emit an event, calling all registered listeners.
function M.emit(self, event, ...)
  local callbacks = self.listeners[event]
  if not callbacks then
    return
  end
  for _, cb in ipairs(callbacks) do
    cb(...)
  end
end

--- Remove all listeners for the given event.
local function clear_listeners(emitter, event)
  if emitter.listeners[event] then
    emitter.listeners[event] = nil
  end
end

--- Create a one-shot listener that removes itself after firing.
M.once = function(self, event, callback)
  local function wrapper(...)
    self:off(event, wrapper)
    callback(...)
  end
  self:on(event, wrapper)
end

function log_event(event, data)
  print(string.format("[%s] %s", event, tostring(data)))
end

return M
