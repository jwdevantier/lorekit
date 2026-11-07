map = {}

function map.any(m, fn)
    for k, v in pairs(m) do
        if fn(k, v) then
            return true
        end
    end
    return false
end

function map.all(m, fn)
    for k, v in pairs(m) do
        if not fn(k, v) then
            return false
        end
    end
    return true
end

function map.mapval(m, fn)
    local result = {}
    for k, v in pairs(m) do
        result[k] = fn(v)
    end
    return result
end

function map.mapkey(m, fn)
    local result = {}
    for k, v in pairs(m) do
        result[fn(k)] = v
    end
    return result
end

function map.filter(m, fn)
    local result = {}
    for k, v in pairs(m) do
        if fn(k, v) then
            result[k] = v
        end
    end
    return result
end

function map.reduce(m, fn, init)
    local acc = init
    for _, v in pairs(m) do
        acc = fn(acc, v)
    end
    return acc
end

return map
