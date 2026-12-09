/// Adds up the positive items.
pub fn process(items: &[i32]) -> i32 {
    let mut total = 0;
    for item in items {
        if *item > 0 {
            total += item;
        }
    }
    total
}

pub fn undocumented(items: &[i32]) -> i32 {
    items.len() as i32
}
