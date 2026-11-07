arr = {}

function arr.first(t, fn)
    for _, v in ipairs(t) do
        if fn(v) then
            return v
        end
    end
    return nil
end

function arr.any(t, fn)
    for _, v in ipairs(t) do
        if fn(v) then
            return true
        end
    end
    return false
end

function arr.all(t, fn)
    for _, v in ipairs(t) do
        if not fn(v) then
            return false
        end
    end
    return true
end

function arr.map(t, fn)
    local result = {}
    for _, v in ipairs(t) do
        table.insert(result, fn(v))
    end
    return result
end

function arr.filter(t, fn)
    local result = {}
    for _, v in ipairs(t) do
        if fn(v) then
            table.insert(result, v)
        end
    end
    return result
end

function arr.sort(t, fn)
    table.sort(t, fn)
    return t
end

function arr.reduce(t, fn, init)
    local acc = init
    for _, v in ipairs(t) do
        acc = fn(acc, v)
    end
    return acc
end

function arr.reverse(t)
    local n = #t
    for i = 1, math.floor(n / 2) do
        t[i], t[n - i + 1] = t[n - i + 1], t[i]
    end
    return t
end

return arr
