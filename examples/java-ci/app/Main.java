public class Main {
    static final String VERSION = "1.0.0";

    static String greeting() {
        return "hello from likedocker CI v" + VERSION;
    }

    public static void main(String[] args) {
        System.out.println(greeting());
    }
}
