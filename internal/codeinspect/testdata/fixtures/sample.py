def process(items):
    total = 0
    for item in items:
        if item:
            total += item
        else:
            total -= 1
    return total


def undocumented():
    pass
