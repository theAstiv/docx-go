# Sample report

A paragraph with *emphasis*, **strong**, ***both***, ~~struck~~ and `inline code`.
A soft line break joins this line to the previous one.  
A hard line break starts this line.<br>And an HTML break this one.

Escapes \*stay\* literal &amp; entities resolve: &copy; &#169;.

## Lists

- First bullet
- Second bullet
  - Nested bullet
    1. Nested number one
    2. Nested number two
- Third bullet

3. Starts at three
4. Four

   A second paragraph in item four.

5. Five

- [x] Done task
- [ ] Open task

## Code

```go
func main() {
	fmt.Println("tab-indented")
    // four spaces
}
```

    indented code block

## Quotes

> A block quote with **strong** text.
>
> > A nested quote.

## Table

| Left | Center | Right |
|:-----|:------:|------:|
| a    | `b`    | 1     |
| c    | **d**  | 22    |

| Second |
|--------|
| table  |

## Links and images

See [docx-go](https://github.com/theAstiv/docx-go "Project page"), <https://example.com>,
www.example.org, <someone@example.com>, a [relative link](other.md) and the
[lists section](#lists).

![A red square](image.png "Red square")

![Remote image](https://example.com/logo.png)

---

### Heading three

#### Heading four

##### Heading five

###### Heading six

<div>raw html block</div>

The end.
