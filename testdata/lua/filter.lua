--- A Pandoc filter that processes code blocks and divs.
-- Demonstrates the table-field function pattern used by Quarto/Pandoc.

local function is_hidden(el)
  return el.classes:includes("hidden")
end

return {
  --- Transform code blocks with custom classes.
  CodeBlock = function(el)
    if is_hidden(el) then
      return pandoc.Null()
    end
    return el
  end,

  --- Process div elements for layout.
  Div = function(div)
    if div.classes:includes("panel") then
      div.attributes["role"] = "region"
    end
    return div
  end,

  traverse = "topdown",
}
