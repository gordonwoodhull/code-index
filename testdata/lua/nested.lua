-- Test file for nested function extraction at various depths.

local M = {}

-- Top-level function containing nested declarations.
function outer()
  -- Nested local function
  local function inner_helper(x)
    return x + 1
  end

  -- Nested function M.name style
  function utils.process(data)
    return data
  end

  -- Nested local var = function style
  local transform = function(val)
    return val * 2
  end

  return {
    -- Table field function inside a function
    Handler = function(el)
      return el
    end,

    -- Bracket key function
    ['special'] = function(args)
      return args
    end,
  }
end

-- Top-level local function
local function top_local()
  return true
end

--- Module setup
M.setup = function(config)
  return config
end

return M
