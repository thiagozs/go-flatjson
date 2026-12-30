# go-flatjson

[English](README.md) · **Português (Brasil)**

O FlatJSON grava os nomes das propriedades uma única vez por coleção de objetos JSON. Cada registro fornece os valores na ordem das colunas. O resultado é um documento JSON válido que qualquer leitor de JSON pode interpretar.

**Go 1.27** · Apenas a biblioteca padrão · [Protocolo](docs/protocol.md) · [Exemplos](examples/)

## Como funciona

Considere dois registros em JSON padrão.

```json
[{"name":"Amy","age":33},{"name":"Jo","age":21}]
```

O formato padrão armazena dois valores por registro porque o esquema tem duas colunas.

```json
{"columns":["name","age"],"lines":["Amy",33,"Jo",21]}
```

| Modo | Conteúdo de `lines` | Processamento incremental |
| --- | --- | --- |
| `ModeFlat` (padrão) | `["Amy",33,"Jo",21]` | Sim |
| `ModeRow` | `[["Amy",33],["Jo",21]]` | Sim |
| `ModeColumn` | `[["Amy","Jo"],[33,21]]` | Não |

Os formatos por linha e por coluna incluem `"mode":"row"` ou `"mode":"column"`. Arrays aninhados continuam sendo valores de uma única célula. Em coleções pequenas, os metadados podem aumentar o tamanho do documento.

## Instalação

```sh
go get github.com/thiagozs/go-flatjson
go install github.com/thiagozs/go-flatjson/cmd/flatjson@latest
```

Para instalar a ferramenta de linha de comando a partir do repositório local, execute `go install ./cmd/flatjson`.

## Primeiros passos

```go
package main

import (
    "fmt"
    "log"

    "github.com/thiagozs/go-flatjson"
)

type Person struct {
    Name string `json:"name"`
    Age  int    `json:"age"`
}

func main() {
    people := []Person{{"Amy", 33}, {"Jo", 21}}
    data, err := flatjson.Marshal(people)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(string(data))

    restored, err := flatjson.Decode[Person](data)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(restored)
}
```

| Tarefa | API |
| --- | --- |
| Serializar e desserializar coleções em Go | `Marshal`, `MarshalIndent`, `Unmarshal`, `Encode[T]`, `Decode[T]` |
| Configurar a conversão | `MarshalWithOptions`, `UnmarshalWithOptions` |
| Converter JSON sem definir structs | `Pack`, `Unpack` |
| Validar mensagens e consultar metadados | `Valid`, `Validate`, `ValidateWithOptions`, `Inspect` |

## Campos ausentes e conversão de JSON

Por padrão, registros dinâmicos precisam ter as mesmas chaves. Use `WithUnion(true)` para incluir todas as chaves encontradas na coleção.

```go
packed, err := flatjson.Pack(input,
    flatjson.WithMode(flatjson.ModeRow),
    flatjson.WithUnion(true),
    flatjson.WithMissing(flatjson.MissingPresence))
if err != nil { return err }
original, err := flatjson.Unpack(packed)
```

| Política | Efeito |
| --- | --- |
| `MissingNull` (padrão) | **Um campo ausente e um campo com valor nulo ficam indistinguíveis.** |
| `MissingError` | Rejeita registros com campos ausentes. |
| `MissingPresence` | Preserva ausências com um mapa de bits por registro. Exige processamento em lote. |

Para entradas homogêneas compatíveis, a conversão preserva a semântica do JSON. Espaços, escapes e ordem das chaves podem mudar. Use chaves únicas e Unicode válido. A seleção de colunas descarta as propriedades que ficaram de fora.

## Tipos e configuração

Passe um slice ou array de objetos. Um slice tipado com valor nil gera uma coleção vazia. Cada registro deve gerar um objeto. As células aceitam escalares, arrays, slices, ponteiros, interfaces, objetos aninhados e valores nulos.

As colunas de structs seguem a ordem de declaração e as regras das tags JSON para campos promovidos e conflitos de nomes. Campos omitidos por `omitempty` ou `omitzero` mantêm a posição da coluna. O pacote `encoding/json` trata métodos personalizados de JSON e texto, datas, durações, bytes em base64, `RawMessage` e limites numéricos. Ele rejeita ciclos e números não finitos.

- **Ordenação.** Mapas com chaves de texto seguem a ordem do JSON do Go. `Pack` usa a ordem de aparição. `WithSortedColumns(true)` ordena os nomes inferidos.
- **Seleção.** `WithColumns` e `WithSchema` definem a ordem de saída e exigem as mesmas colunas na leitura. `WithRejectUnknownFields(true)` rejeita campos extras na seleção e campos desconhecidos na leitura de structs.
- **Padrões.** `WithStrictValidation`, `WithEscapeHTML` e `WithUseNumber` vêm habilitados. Interfaces recebem números como `json.Number`. `WithRejectNull(true)` rejeita células nulas, inclusive as que representam ausências. `WithVersion(1)` inclui a versão do protocolo. `WithMode` afeta apenas a escrita.
- **Limites.** `WithMaxPayloadSize`, `WithMaxRecords`, `WithMaxColumns` e `WithMaxDepth` começam em zero (sem limite). Configure os quatro para dados de fontes externas. O tamanho abrange a entrada e a saída em lote. A profundidade inclui o envelope. Limite os bytes no transporte antes da leitura, pois operações em lote podem alocar memória antes de detectar o excesso. Evite unir campos sem limites em dados esparsos.

## Reutilização de esquemas

```go
r := flatjson.NewRegistry(128)
s := flatjson.Schema{ID:"person.v1", Columns:[]string{"name","age"}}
if err := r.Register(s); err != nil { return err }
b, err := flatjson.MarshalWithOptions(people,
    flatjson.WithRegistry(r), flatjson.WithSchemaReference(s.ID))
if err != nil { return err }
return flatjson.UnmarshalWithOptions(b, &out, flatjson.WithRegistry(r))
```

Use `SchemaFor[T]`, `SchemaFromType` ou `SchemaFromJSON` (um objeto) para inferir colunas. O cache sincronizado de tipos guarda até 512 entradas. `Schema.Validate` verifica os nomes. `Equal` considera o ID e a versão. `Compatible` verifica apenas o prefixo das colunas, sem conferir os tipos das células. `Fingerprint` retorna o hash SHA-256 em hexadecimal minúsculo do esquema serializado em JSON pelo Go.

## Streaming

`NewEncoder(w).Encode` e `NewDecoder(r).Decode` mantêm uma mensagem completa em memória. Configure limites com `NewEncoderWithOptions` e `NewDecoderWithOptions`. Reutilize o decodificador porque ele antecipa a leitura de dados.

Para coleções grandes, consulte [Stream e Consume](examples/examples.go).

1. Chame `Begin`, depois `WriteRecord` para cada registro e `End` para encerrar a mensagem com uma quebra de linha.
2. Leia o esquema com `Decoder.Begin`. Chame `ReadRecord` até receber `io.EOF` para validar os delimitadores finais.

O uso de memória depende do esquema e do maior registro. Descarte fluxos com erro. Evite o uso simultâneo do mesmo codificador ou decodificador. Os métodos com contexto verificam o cancelamento entre operações. Para interromper uma operação de entrada ou saída bloqueada, defina um prazo ou feche a conexão.

## HTTP e compressão

Use o alias `flathttp` para distinguir o pacote de integração de `net/http`. Veja os [exemplos de servidor e cliente](examples/examples.go).

```go
import (
    "net/http"

    flathttp "github.com/thiagozs/go-flatjson/http"
)
```

- `Write` usa JSON convencional como opção inicial e seleciona `application/vnd.flatjson+json` quando o cliente aceita explicitamente esse tipo com preferência suficiente. O projeto define esse tipo de mídia sem reivindicar registro oficial. As respostas variam conforme `Accept` e `Accept-Encoding`.
- `Decode` verifica `Content-Type` e `Content-Encoding`. O limite inicial de `Options.MaxBytes` é de 8 MiB tanto para o corpo comprimido quanto para o descomprimido. `Options.Codec` configura o FlatJSON. Encerre o processamento em caso de erro, pois os auxiliares enviam respostas genéricas de erro.

### Gin

```go
router.GET("/people", func(c *gin.Context) {
    if err := flathttp.Write(c.Writer, c.Request, http.StatusOK, people); err != nil {
        _ = c.Error(err)
    }
})
```

### GZIP, DEFLATE, ZLIB

Use `gzip.NewWriter`, `flate.NewWriter` ou `zlib.NewWriter` e feche o compressor após `End`. Na leitura, passe o leitor correspondente para `NewDecoder` e leia até o fim para verificar os dados de controle finais. Consulte [Compress](examples/examples.go).

Para usar Brotli ou Zstandard, chame `brotli.NewWriter(w)` ou `zstd.NewWriter(w)` na aplicação com `andybalholm/brotli` ou `klauspost/compress/zstd`. Negocie a codificação no middleware e desative o gzip integrado para evitar compressão dupla.

## Linha de comando

```sh
flatjson pack input.json --mode row -o rows.json
flatjson unpack rows.json --pretty
flatjson validate rows.json
flatjson inspect rows.json
flatjson stats input.json --json
flatjson compare input.json
flatjson benchmark input.json
flatjson version
cat input.json | flatjson pack --gzip | flatjson unpack --gzip
```

Use `-i` e `-o` para arquivos ou conecte comandos pela entrada e saída padrão. Para sobrescrever arquivos, use `--force`.

- `--max-size` limita o tamanho a 64 MiB por padrão, inclusive para a entrada descomprimida e o JSON reconstruído.
- `--schema` lê um arquivo JSON com o esquema. Um ID habilita referências.
- `--strict=false` permite unir campos e flexibiliza a validação. Adicione `--presence` para preservar ausências.
- `--stats` envia diagnósticos para stderr. `--json` formata as estatísticas em JSON.

Os códigos de saída são 0 para sucesso, 1 para erros de processamento e 2 para erros de uso. `compare` conta todos os bytes da entrada, inclusive espaços. A redução percentual é 100 × (entrada − saída) / entrada. O comando `benchmark` mede cada operação uma vez.

## Exemplos e testes

- [JSON padrão e FlatJSON](examples/json_test.go)
- [Pedidos aninhados, atualizações parciais, reutilização de esquemas e 1.000 leituras de sensores](examples/advanced_test.go)
- [Testes de compressão](examples/examples_test.go)

```sh
go test -v ./examples
go test -race ./...
go vet ./...
go test -fuzz FuzzEnvelope -fuzztime=30s
go test -fuzz FuzzStructEncoding -fuzztime=30s
```

## Economia de espaço

O [exemplo com duas pessoas](examples/json_test.go) e o [teste de sensores](examples/advanced_test.go) serializam os mesmos registros em cada formato e conferem os valores após a leitura. Para reproduzir as duas comparações sem usar o cache de testes do Go, execute o comando abaixo.

```sh
go test -count=1 -v ./examples -run 'Test(StandardJSON|FlatJSON|CompareSensorPayloads)$'
```

| Conjunto de dados | Modo | JSON padrão (bytes) | FlatJSON (bytes) | Economia |
| --- | --- | ---: | ---: | ---: |
| 2 pessoas | Flat | 92 | 85 | 7,61% |
| 1.000 leituras de sensores | Flat | 121.878 | 32.987 | 72,93% |
| 1.000 leituras de sensores | Row | 121.878 | 35.000 | 71,28% |
| 1.000 leituras de sensores | Column | 121.878 | 33.011 | 72,91% |

A economia compara o tamanho em bytes com o JSON padrão sem indentação, ambos sem compressão. Os dados dos sensores repetem nomes de campos mais longos em mais registros. Por isso, compartilhar esses nomes economiza mais bytes por registro. Os benchmarks abaixo usam outro conjunto de dados.

## Benchmarks

```sh
go test -run '^$' -bench . -benchmem -benchtime=1x
go test -run '^$' -bench 'BenchmarkCodec/small/1000$' -benchmem -count=5
```

A [suíte](benchmark_test.go) cobre 1, 2, 10, 100, 1.000, 10.000 e 100.000 registros com três campos curtos ou vinte campos longos. Defina `FLATJSON_MILLION=1` para testar um milhão em máquinas com memória suficiente. O GZIP usa a compressão padrão. Os testes de desserialização usam 1.000 registros pequenos.

Tamanhos medidos com 1.000 registros pequenos no Go 1.27.0, Linux amd64, Intel Core Ultra 7 355, com uma iteração por caso.

| Formato | Bytes | Bytes com GZIP |
| --- | ---: | ---: |
| JSON padrão | 34391 | 2388 |
| Flat | 15430 | 2298 |
| Row | 17443 | 2294 |
| Column | 15452 | 1920 |

A leitura em lote reconstrói o JSON padrão antes de desserializar, e a serialização de mapas ou a conversão com `Pack` cria um mapa por registro. A serialização de structs não faz nenhuma das duas coisas. Uma única iteração é insuficiente para avaliar a taxa de processamento. Teste com seus dados e as configurações de compressão do seu ambiente.

## FlatJSON e JSON com GZIP

O [`BenchmarkGZIP`](benchmark_gzip_test.go) mede os dois lados de uma transferência. A codificação inclui serialização e compressão. A decodificação inclui descompressão e desserialização. Os registros são leituras de sensores com quatro campos e valores pseudoaleatórios com semente fixa. O GZIP usa a compressão padrão, e o compressor e o descompressor são reaproveitados.

```sh
go test -run '^$' -bench '^BenchmarkGZIP$' -benchmem -count=8 -benchtime=200ms
```

Medianas de 8 execuções no Go 1.27.0, Linux amd64, Intel Core Ultra 7 355, fixadas nos núcleos de desempenho com `taskset -c 0-3`. A medição foi feita em um notebook com outros programas abertos e os tempos variaram entre execuções, então trate-os como ordem de grandeza. Os tamanhos e as contagens de alocações são muito mais estáveis.

### 1.000 registros

| Formato | Bytes trafegados | Codificação (µs) | Codificação B/op | Codificação allocs/op | Decodificação (µs) | Decodificação B/op | Decodificação allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| JSON | 124.710 | 264 | 131.544 | 3 | 409 | 104.187 | 911 |
| JSON + GZIP | 9.951 | 679 | 150.580 | 4 | 563 | 104.894 | 921 |
| Flat | 35.819 | 465 | 394.490 | 22 | 1.083 | 598.272 | 962 |
| Flat + GZIP | 8.609 | 753 | 438.207 | 25 | 1.233 | 599.318 | 970 |
| Row | 37.832 | 507 | 396.104 | 23 | 1.093 | 598.448 | 965 |
| Row + GZIP | 8.632 | 815 | 442.204 | 25 | 1.404 | 599.526 | 974 |
| Column | 35.843 | 549 | 395.336 | 22 | 1.071 | 696.904 | 970 |
| Column + GZIP | 8.067 | 724 | 435.659 | 25 | 1.439 | 698.277 | 981 |

### Por tamanho da coleção

CPU é a soma dos tempos de codificação e decodificação. O ponto de equilíbrio é a largura de banda abaixo da qual os bytes economizados em relação a JSON + GZIP compensam o tempo extra de CPU.

| Registros | Formato | Bytes trafegados | CPU (µs) | Equilíbrio contra JSON + GZIP |
| ---: | --- | ---: | ---: | ---: |
| 10 | JSON + GZIP | 241 | 18 | |
| 10 | Flat + GZIP | 233 | 39 | 3,0 Mbit/s |
| 10 | Column + GZIP | 248 | 39 | nunca (maior) |
| 100 | JSON + GZIP | 1.174 | 121 | |
| 100 | Flat + GZIP | 1.010 | 222 | 13,0 Mbit/s |
| 100 | Column + GZIP | 998 | 236 | 12,3 Mbit/s |
| 1.000 | JSON + GZIP | 9.951 | 1.242 | |
| 1.000 | Flat + GZIP | 8.609 | 1.986 | 14,4 Mbit/s |
| 1.000 | Column + GZIP | 8.067 | 2.163 | 16,4 Mbit/s |
| 10.000 | JSON + GZIP | 98.006 | 10.779 | |
| 10.000 | Flat + GZIP | 84.178 | 16.213 | 20,4 Mbit/s |
| 10.000 | Column + GZIP | 74.526 | 18.136 | 25,5 Mbit/s |

O ponto de equilíbrio é `8 × bytes economizados / segundos extras de CPU`. O cálculo considera uma transferência por vez, com codificação, transmissão e decodificação em sequência, e ignora latência, comportamento do TCP e pressão no GC sob concorrência.

### Quando a redução do payload compensa

- **GZIP disponível nas duas pontas.** Em redes entre serviços, prefira JSON + GZIP. FlatJSON + GZIP elimina até 24% mais bytes neste teste (Column, 10.000 registros), mas custa de 1,5 a 2,1 vezes mais CPU entre 10 e 10.000 registros e aloca mais. Só ajuda em enlaces abaixo de cerca de 25 Mbit/s, ou quando o byte custa muito mais que o tempo de CPU. Com 1.000 registros, um milhão de transferências economiza 1,3 GB (Flat) ao custo de cerca de 750 segundos extras de CPU.
- **Sem possibilidade de compressão.** Flat é 71% menor que JSON com 1.000 registros e compensa o custo de CPU abaixo de cerca de 800 Mbit/s.
- **JSON + GZIP contra JSON puro.** Com 1.000 registros, a compressão compensa abaixo de cerca de 1,6 Gbit/s.

A serialização de structs chama o `encoding/json` uma vez e copia as células do resultado. A maior parte do custo extra está na desserialização, que reconstrói o JSON padrão e depois o processa com o `encoding/json`. Mapas e `Pack` ainda criam um mapa por registro ao serializar. O pacote [`http`](http/http.go) cria um compressor GZIP a cada resposta e, por isso, aloca mais do que mostram estes números. Os resultados dependem dos dados: ajuste `sensorReadings` para se parecer com os seus antes de decidir.

## Licença

[MIT](LICENSE)

## Autor

Thiago Zilli Sarmento
